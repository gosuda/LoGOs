"""Qualify a packaged SDK on this host or combine release receipts."""

import argparse
import hashlib
import json
import os
import platform
import re
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import time
import zipfile
from collections.abc import Iterator
from dataclasses import dataclass
from pathlib import Path, PurePosixPath, PureWindowsPath
from typing import Literal, TypedDict

TARGETS = {f'{system}/{arch}' for system in ('linux', 'darwin', 'windows')
           for arch in ('amd64', 'arm64')}
EXE = '.exe' if os.name == 'nt' else ''
LOGOS = '''package main

import (
    "fmt"
    "os"
    "strconv"
)

func double(s string) (int, error) {
    n := strconv.Atoi(s)?
    return 2 * n, nil
}

func main() {
    n, err := double(os.Args[1])
    if err != nil {
        fmt.Println("parse error")
        return
    }
    fmt.Println(n)
}
'''
PLAIN = '''package main

import "fmt"

func main() { fmt.Println(42) }
'''


class Command(TypedDict):
    argv: list[str]
    cwd: str
    exit_code: int | None
    stdout: str
    stderr: str
    outcome: str
    seconds: float | None


class Phase(TypedDict, total=False):
    root: str
    cache: str
    empty_caches: bool
    goroot: str
    tooldir: str
    go: str
    logos: str
    gofmt: str


class Receipt(TypedDict, total=False):
    revision: str
    archive: str
    host: str
    target: str
    mode: str
    status: str
    stage: str
    sha256: str
    failure: str
    commands: dict[str, Command]
    cold: Phase
    warm: Phase


def validate_archive_path(name: str, kind: str) -> PurePosixPath:
    if not name or name.startswith('/') or ':' in name or '\\' in name:
        raise ValueError(f'unsafe {kind} path: {name}')
    rel = PurePosixPath(name)
    if '..' in rel.parts:
        raise ValueError(f'unsafe {kind} path: {name}')
    return rel


def validate_zip_path(name: str) -> None:
    validate_archive_path(name, 'ZIP')


def extract_tar(package: tarfile.TarFile, destination: Path) -> None:
    resolved_dest = destination.resolve()
    has_data_filter = hasattr(tarfile, 'data_filter')
    for member in package:
        if not (member.isfile() or member.isdir()):
            raise ValueError(f'unexpected tar member: {member.name}')
        rel = validate_archive_path(member.name, 'tar')
        target_path = (resolved_dest / Path(*rel.parts)).resolve()
        if target_path != resolved_dest and not target_path.is_relative_to(resolved_dest):
            raise ValueError(f'unsafe tar path: {member.name}')
        if has_data_filter:
            package.extract(member, destination, filter='data')
        else:
            clean = tarfile.TarInfo(name=member.name)
            clean.type = member.type
            clean.size = member.size
            clean.mtime = member.mtime
            clean.mode = 0o755 if (member.isdir() or bool(member.mode & 0o111)) else 0o644
            stream = package.extractfile(member) if member.isfile() else None
            if member.isdir():
                target_path.mkdir(parents=True, exist_ok=True)
                target_path.chmod(clean.mode)
            else:
                target_path.parent.mkdir(parents=True, exist_ok=True)
                with target_path.open('wb') as out:
                    if stream is not None:
                        shutil.copyfileobj(stream, out)
                target_path.chmod(clean.mode)


def extract(archive: Path, destination: Path) -> Path:
    destination.mkdir()
    resolved_dest = destination.resolve()
    if archive.suffix == '.zip':
        with zipfile.ZipFile(archive) as sdk:
            for item in sdk.infolist():
                validate_zip_path(item.filename)
                unix_mode = (item.external_attr >> 16) & 0xFFFF
                file_type = unix_mode & 0o170000
                if file_type not in (0, 0o100000, 0o040000):
                    raise ValueError(f'unexpected ZIP member: {item.filename}')
                extracted = Path(sdk.extract(item, destination)).resolve()
                if extracted != resolved_dest and not extracted.is_relative_to(resolved_dest):
                    raise ValueError(f'unsafe ZIP path: {item.filename}')
                if not item.is_dir() and (unix_mode & 0o111):
                    extracted.chmod(0o755)
    else:
        with tarfile.open(archive, 'r:gz') as package:
            extract_tar(package, destination)
    roots = list(destination.iterdir())
    if len(roots) != 1 or not roots[0].is_dir():
        raise ValueError('expected one SDK directory')
    return roots[0]


def environment(cache: Path) -> dict[str, str]:
    env = {k: v for k, v in os.environ.items() if not k.startswith(('GO', 'CGO_', 'LOGOS_'))}
    env.update(GOENV='off', GOWORK='off', GOTOOLCHAIN='local', GOPROXY='off',
               GOCACHE=str(cache / 'build'), GOMODCACHE=str(cache / 'modules'),
               GOPATH=str(cache / 'path'), CGO_ENABLED='0')
    return env


def stock_version() -> str:
    installer = Path(__file__).resolve().parents[3] / '.github/scripts/install-ci-tool.sh'
    versions = re.findall(r'^\s*release=(go\d+\.\d+\.\d+)$', installer.read_text(encoding='utf-8'), re.MULTILINE)
    if len(versions) != 1:
        raise ValueError('expected one upstream Go pin in install-ci-tool.sh')
    return versions[0]


def stock_driver(work: Path) -> Path:
    upstream = os.environ.get('UPROOT1274')
    selected = str(Path(upstream) / 'bin' / ('go' + EXE)) if upstream else shutil.which('go')
    if not selected:
        raise ValueError('stock Go unavailable')
    stock = Path(selected).resolve(strict=True)
    stock_root = stock.parents[1]
    if (stock_root == Path(os.environ['GITHUB_WORKSPACE']).resolve() or stock.is_relative_to(work)
            or (stock_root / 'bin' / ('logos' + EXE)).exists() or (stock_root / 'src/logos').exists()
            or (upstream and Path(upstream).resolve() != stock_root)):
        raise ValueError(f'not a separate upstream Go installation: {stock}')
    return stock


def save(evidence: Path, report: Receipt) -> None:
    pending = evidence / 'sdk.tmp'
    pending.write_text(json.dumps(report) + '\n', encoding='utf-8')
    pending.replace(evidence / 'sdk.json')


@dataclass(frozen=True)
class Qualification:
    report: Receipt
    evidence: Path

    def execute(self, label: str, *args: str | Path, cwd: Path,
                env: dict[str, str] | None = None, timeout: float = 120) -> str:
        report, evidence = self.report, self.evidence
        argv = [str(arg) for arg in args]
        report['stage'] = label
        report['failure'] = f'interrupted during {label}'
        command: Command = {'argv': argv, 'cwd': str(cwd), 'exit_code': None, 'stdout': '',
                            'stderr': '', 'outcome': 'started', 'seconds': 0}
        report['commands'][label] = command
        save(evidence, report)
        start = time.monotonic()
        try:
            result = subprocess.run(argv, cwd=cwd, env=env, capture_output=True, text=True,
                                    errors='replace', timeout=timeout, check=False)
        except subprocess.TimeoutExpired as error:
            command.update(outcome='timeout', stdout=(error.stdout or b'')[:2048].decode(errors='replace'),
                           stderr=(error.stderr or b'')[:2048].decode(errors='replace'))
            report['failure'] = f'{label} timed out after {timeout}s'[:512]
            raise ValueError(f'{label} timed out after {timeout}s') from error
        except OSError as error:
            command.update(outcome='launch-error', stderr=str(error)[:2048])
            report['failure'] = f'{label}: {error}'[:512]
            raise ValueError(f'{label}: {error}') from error
        else:
            output = result.stdout.strip()
            command.update(exit_code=result.returncode, stdout=output[:2048], stderr=result.stderr[:2048],
                           outcome='exited')
            if result.returncode:
                raise ValueError(f'{label} exited {result.returncode}: {result.stderr or output}')
            return output
        finally:
            command['seconds'] = time.monotonic() - start
            save(evidence, report)


def smoke(root: Path, work: Path, report: Receipt, evidence: Path) -> None:
    target = report['target']
    tools = Path('pkg/tool') / target.replace('/', '_')
    cache = work / 'cache'
    env = environment(cache)
    qualification = Qualification(report, evidence)
    original_path = env['PATH']
    for key in ('GOCACHE', 'GOMODCACHE'):
        Path(env[key]).mkdir(parents=True)

    def run(label: str, cwd: Path, *args: str | Path, expected: str | None = None) -> str:
        output = qualification.execute(label, *args, cwd=cwd, env=env)
        if expected is not None and output != expected:
            raise ValueError(f'{label}: expected {expected!r}, got {output!r}')
        return output

    def identify(phase: Literal['cold', 'warm'], sdk: Path) -> None:
        report['stage'] = f'{phase}-tools'
        env['PATH'] = str(sdk / 'bin') + os.pathsep + original_path
        info: Phase = {'root': str(sdk), 'cache': env['GOCACHE'],
                               'empty_caches': all(not any(Path(env[k]).iterdir())
                                                   for k in ('GOCACHE', 'GOMODCACHE'))}
        report[phase] = info
        for name in ('compile', 'asm', 'link'):
            tool = sdk / tools / (name + EXE)
            if not tool.is_file() or not os.access(tool, os.X_OK):
                raise ValueError(f'missing executable: {tool}')
        for name in ('go', 'logos'):
            driver = sdk / 'bin' / (name + EXE)
            if not driver.is_file() or driver.is_symlink() or not os.access(driver, os.X_OK):
                raise ValueError(f'missing executable: {driver}')
            found = shutil.which(name + EXE, path=env['PATH'])
            if not found or Path(found).resolve() != driver.resolve():
                raise ValueError(f'expected packaged driver {driver}')
            info[name] = str(driver)
            values = run(f'{phase}-{name}-env', work, driver, 'env', 'GOROOT', 'GOTOOLDIR',
                         'GOHOSTOS', 'GOHOSTARCH').splitlines()
            if values != [str(sdk), str(sdk / tools), *target.split('/')]:
                raise ValueError(f'{name} resolved outside native SDK: {values}')
            info.update(goroot=values[0], tooldir=values[1])
        formatter = sdk / 'bin' / ('gofmt' + EXE)
        if not formatter.is_file() or not os.access(formatter, os.X_OK):
            raise ValueError(f'missing executable: {formatter}')
        found = shutil.which('gofmt' + EXE, path=env['PATH'])
        if not found or Path(found).resolve() != formatter:
            raise ValueError(f'expected packaged driver {formatter}')
        info['gofmt'] = str(formatter)
        probe = work / 'gofmt-probe.go'
        probe.write_bytes(b'package main\n\nfunc main() {}\n')
        run(f'{phase}-gofmt', work, formatter, '-l', probe, expected='')

    identify('cold', root)
    go, logos = root / 'bin' / ('go' + EXE), root / 'bin' / ('logos' + EXE)
    version = run('go-version', work, go, 'version')
    if not version.startswith('go version go') or not version.endswith(' ' + target):
        raise ValueError(f'unexpected Go version: {version}')
    run('logos-version', work, logos, 'version', expected='logos' + version[2:])
    if 'logos <command> [arguments]' not in run('logos-help', work, logos, 'help'):
        raise ValueError('unexpected logos help')
    plain, language = work / 'plain', work / 'language'
    for folder, filename, source in ((plain, 'main.go', PLAIN), (language, 'main.lgo', LOGOS)):
        folder.mkdir()
        (folder / 'go.mod').write_text(f'module example.com/{folder.name}\n\ngo 1.27\n', encoding='utf-8')
        (folder / filename).write_text(source, encoding='utf-8')
    run('plain-run', plain, go, 'run', '.', expected='42')
    run('logos-run', language, logos, 'run', '.', '21', expected='42')
    run('logos-error', language, logos, 'run', '.', 'invalid', expected='parse error')
    run('eject', language, logos, 'eject', '-o', 'out')
    report['stage'] = 'relocation'
    moved = root.rename(work / 'relocated SDK')
    if root.exists():
        raise ValueError('original SDK still present after relocation')
    identify('warm', moved)
    binary = work / ('warm' + EXE)
    run('warm-build', language, moved / 'bin' / ('logos' + EXE), 'build', '-o', binary, '.')
    run('warm-run', work, binary, '21', expected='42')

    env = environment(work / 'stock-cache')
    report['stage'] = 'stock-driver'
    stock = stock_driver(work)
    stock_root = stock.parents[1]
    env['PATH'] = str(stock.parent) + os.pathsep + original_path
    pin = stock_version()
    run('stock-version', work, stock, 'version', expected=f'go version {pin} {target}')
    run('stock-compiler', work, stock, 'tool', 'compile', '-V', expected=f'compile version {pin}')
    run('stock-env', work, stock, 'env', 'GOROOT', 'GOHOSTOS', 'GOHOSTARCH',
        expected='\n'.join([str(stock_root), *target.split('/')]))
    run('stock-build', language / 'out', stock, 'build', '-o', work / ('ejected' + EXE), '.')
    run('stock-run', work, work / ('ejected' + EXE), 'invalid', expected='parse error')


def verify_digest(snapshot: Path, sums: Path, report: Receipt) -> None:
    with snapshot.open('rb') as stream:
        report['sha256'] = hashlib.file_digest(stream, 'sha256').hexdigest()
    matches = [line.split()[0].lower() for line in sums.read_text(encoding='utf-8').splitlines()
               if re.fullmatch(r'[0-9a-fA-F]{64} [ *]' + re.escape(report['archive']), line)]
    if matches != [report['sha256']]:
        raise ValueError('missing, ambiguous or mismatched SHA256 digest')


def initial_report(revision: str, archive: str, target: str) -> Receipt:
    machine = platform.machine().lower()
    arch = {'x86_64': 'amd64', 'aarch64': 'arm64'}.get(machine, machine)
    host = f'{platform.system().lower()}/{arch}'
    return {'revision': revision, 'archive': archive, 'host': host, 'target': target,
            'mode': 'inspection', 'status': 'failed', 'commands': {}, 'sha256': '',
            'stage': 'preflight', 'failure': 'qualification interrupted during preflight'}


def download(work: Path, report: Receipt, evidence: Path) -> tuple[Path, Path]:
    version = os.environ['SDK_VERSION']
    digest = os.environ['SDK_SUMS_SHA256']
    if not re.fullmatch(r'\d+\.\d+\.\d+', version) or not re.fullmatch('[0-9a-f]{64}', digest):
        raise ValueError('invalid SDK version or SHA256SUMS pin')
    target = report['target']
    extension = 'zip' if target.startswith('windows/') else 'tar.gz'
    if report['archive'] != f"logos-{version}-{target.replace('/', '-')}.{extension}":
        raise ValueError('unexpected release archive')
    url = f"{os.environ['GITHUB_SERVER_URL']}/{os.environ['GITHUB_REPOSITORY']}/releases/download/v{version}"
    sums = work / 'SHA256SUMS'
    archive = work / report['archive']
    qualification = Qualification(report, evidence)
    for label, path in (('download-sums', sums), ('download-archive', archive)):
        qualification.execute(label, 'curl', '-fsSL',
                f'{url}/{path.name}', '-o', path, cwd=work)
        if path == sums:
            report['stage'] = 'verify-sums'
            if hashlib.sha256(sums.read_bytes()).hexdigest() != digest:
                raise ValueError('SHA256SUMS digest mismatch')
    return archive, sums


def qualify(args: argparse.Namespace, revision: str, evidence: Path) -> int:
    archive, sums, target = args.archive, args.sums, args.target
    report = initial_report(revision, archive.name, target)
    save(evidence, report)
    try:
        if report['host'] != target:
            raise ValueError(f"native runner required for {target}, got {report['host']}")
        with tempfile.TemporaryDirectory(prefix='SDK qualification ', dir=evidence.parent) as temp:
            work = Path(temp).resolve()
            if args.release:
                snapshot, sums = download(work, report, evidence)
            else:
                report['stage'] = 'snapshot'
                snapshot = work / ('package.zip' if archive.suffix == '.zip' else 'package.tar.gz')
                shutil.copyfile(archive, snapshot)
            report['stage'] = 'verify-archive'
            verify_digest(snapshot, sums, report)
            report['mode'] = 'native'
            report['stage'] = 'extract'
            report['failure'] = 'interrupted during extraction'
            save(evidence, report)
            smoke(extract(snapshot, work / 'cold SDK'), work, report, evidence)
        report.update(status='passed', stage='complete', failure='')
    except (OSError, ValueError, KeyError, tarfile.TarError, zipfile.BadZipFile, EOFError) as error:
        report['failure'] = (str(error) or type(error).__name__)[:512]
        print(report['failure'], file=sys.stderr)
    save(evidence, report)
    return int(report['status'] != 'passed')


def verify_binary_format(binary: Path, target: str) -> None:
    with binary.open('rb') as stream:
        header = stream.read(4096)
    system, arch = target.split('/')
    if system == 'linux':
        expected_machine = 0x3E if arch == 'amd64' else 0xB7
        if len(header) < 20 or header[:6] != b'\x7fELF\x02\x01':
            raise ValueError(f'expected 64-bit little-endian ELF binary for {target}: {binary.name}')
        (machine,) = struct.unpack_from('<H', header, 18)
        if machine != expected_machine:
            raise ValueError(f'ELF machine {machine:#x} does not match {target}: {binary.name}')
    elif system == 'darwin':
        expected_cpu = 0x01000007 if arch == 'amd64' else 0x0100000C
        if len(header) < 8 or header[:4] != b'\xcf\xfa\xed\xfe':
            raise ValueError(f'expected 64-bit Mach-O binary for {target}: {binary.name}')
        (cputype,) = struct.unpack_from('<I', header, 4)
        if cputype != expected_cpu:
            raise ValueError(f'Mach-O cputype {cputype:#x} does not match {target}: {binary.name}')
    elif system == 'windows':
        expected_machine = 0x8664 if arch == 'amd64' else 0xAA64
        if len(header) < 0x40 or header[:2] != b'MZ':
            raise ValueError(f'expected PE executable for {target}: {binary.name}')
        (pe_offset,) = struct.unpack_from('<I', header, 0x3C)
        if pe_offset < 0 or pe_offset + 6 > len(header) or header[pe_offset:pe_offset + 4] != b'PE\x00\x00':
            raise ValueError(f'missing PE signature for {target}: {binary.name}')
        (machine,) = struct.unpack_from('<H', header, pe_offset + 4)
        if machine != expected_machine:
            raise ValueError(f'PE machine {machine:#x} does not match {target}: {binary.name}')
    else:
        raise ValueError(f'unsupported SDK target: {target}')


def inspect_tree(root: Path, report: Receipt) -> None:
    target = report['target']
    windows = target.startswith('windows/')
    expected_ext = '.zip' if windows else '.tar.gz'
    if not report['archive'].endswith(expected_ext):
        raise ValueError(f'archive extension does not match {target}: {report["archive"]}')
    suffix = '.exe' if windows else ''
    for required_dir in ('src', 'lib', 'pkg/include'):
        directory = root / required_dir
        if not directory.is_dir() or directory.is_symlink():
            raise ValueError(f'missing SDK directory: {directory}')
    for required_file in ('VERSION', 'go.env'):
        metadata = root / required_file
        if not metadata.is_file() or metadata.is_symlink() or metadata.stat().st_size == 0:
            raise ValueError(f'missing SDK metadata file: {metadata}')
    tools = root / 'pkg/tool' / target.replace('/', '_')
    if not tools.is_dir() or tools.is_symlink():
        raise ValueError(f'missing target tool directory: {tools}')
    binaries = [
        *(root / 'bin' / (driver + suffix) for driver in ('go', 'logos', 'gofmt')),
        *(tools / (tool + suffix) for tool in ('compile', 'asm', 'link')),
    ]
    for binary in binaries:
        if not binary.is_file() or binary.is_symlink():
            raise ValueError(f'missing executable: {binary}')
        if not windows and not os.access(binary, os.X_OK):
            raise ValueError(f'non-executable binary: {binary}')
        verify_binary_format(binary, target)


def inspect_archive(args: argparse.Namespace, revision: str, evidence: Path) -> int:
    archive, sums, target = args.archive, args.sums, args.target
    report = initial_report(revision, archive.name, target)
    save(evidence, report)
    try:
        extension = 'zip' if target.startswith('windows/') else 'tar.gz'
        ending = re.escape(target.replace('/', '-') + '.' + extension)
        if not re.fullmatch(r'logos-\d+\.\d+\.\d+-' + ending, archive.name):
            raise ValueError('archive does not match SDK target')
        with tempfile.TemporaryDirectory(prefix='SDK inspection ', dir=evidence.parent) as temp:
            work = Path(temp).resolve()
            report['stage'] = 'snapshot'
            snapshot = work / ('package.zip' if archive.suffix == '.zip' else 'package.tar.gz')
            shutil.copyfile(archive, snapshot)
            report['stage'] = 'verify-archive'
            verify_digest(snapshot, sums, report)
            report['stage'] = 'extract'
            report['failure'] = 'interrupted during extraction'
            save(evidence, report)
            sdk_root = extract(snapshot, work / 'inspected SDK')
            report['stage'] = 'inspect-tools'
            inspect_tree(sdk_root, report)
        report.update(status='passed', stage='complete', failure='')
    except (OSError, ValueError, KeyError, tarfile.TarError, zipfile.BadZipFile, EOFError) as error:
        report['failure'] = (str(error) or type(error).__name__)[:512]
        print(report['failure'], file=sys.stderr)
    save(evidence, report)
    return int(report['status'] != 'passed')


def validate_native(receipt: Receipt) -> None:
    if receipt['host'] != receipt['target']:
        raise ValueError('native SDK host mismatch')
    if receipt['status'] != 'passed':
        return
    target = receipt['target']
    windows = target.startswith('windows/')
    path = PureWindowsPath if windows else PurePosixPath
    suffix = '.exe' if windows else ''
    cold, warm = receipt['cold'], receipt['warm']
    root = path(cold['root'])
    work = root.parent.parent
    moved = work / 'relocated SDK'
    if not root.is_absolute() or '..' in root.parts or root.parent.name != 'cold SDK':
        raise ValueError('invalid native SDK extraction')
    if cold['empty_caches'] is not True or warm['empty_caches'] is not False:
        raise ValueError('invalid native SDK cache history')
    commands = receipt['commands']

    def check(label: str, cwd: PurePosixPath | PureWindowsPath, *args: object,
              expected: str | None = None) -> str:
        result = commands[label]
        output = result['stdout']
        if (type(result['exit_code']) is not int or result['exit_code'] != 0
                or result['cwd'] != str(cwd) or result['argv'] != [str(arg) for arg in args]
                or not isinstance(output, str) or not isinstance(result['stderr'], str)
                or (expected is not None and output != expected)):
            raise ValueError(f'invalid native command: {label}')
        return output

    for phase, info, sdk in (('cold', cold, root), ('warm', warm, moved)):
        tools = sdk / 'pkg/tool' / target.replace('/', '_')
        if (info['root'] != str(sdk) or info['goroot'] != str(sdk) or info['tooldir'] != str(tools)
                or info['cache'] != str(work / 'cache/build')):
            raise ValueError(f'invalid {phase} SDK root, tool directory or cache')
        for driver in ('go', 'logos'):
            binary = sdk / 'bin' / (driver + suffix)
            if info[driver] != str(binary):
                raise ValueError(f'invalid {phase} {driver} driver')
            check(f'{phase}-{driver}-env', work, binary, 'env', 'GOROOT', 'GOTOOLDIR',
                  'GOHOSTOS', 'GOHOSTARCH', expected='\n'.join([str(sdk), str(tools), *target.split('/')]))
        formatter = sdk / 'bin' / ('gofmt' + suffix)
        if info['gofmt'] != str(formatter):
            raise ValueError(f'invalid {phase} gofmt driver')
        check(f'{phase}-gofmt', work, formatter, '-l', work / 'gofmt-probe.go', expected='')
    go, logos = cold['go'], cold['logos']
    version = check('go-version', work, go, 'version')
    if not version.startswith('go version go') or not version.endswith(' ' + target):
        raise ValueError('invalid packaged version')
    check('logos-version', work, logos, 'version', expected='logos' + version[2:])
    if 'logos <command> [arguments]' not in check('logos-help', work, logos, 'help'):
        raise ValueError('invalid packaged help')
    language = work / 'language'
    check('plain-run', work / 'plain', go, 'run', '.', expected='42')
    check('logos-run', language, logos, 'run', '.', '21', expected='42')
    check('logos-error', language, logos, 'run', '.', 'invalid', expected='parse error')
    check('eject', language, logos, 'eject', '-o', 'out')
    binary = work / ('warm' + suffix)
    check('warm-build', language, warm['logos'], 'build', '-o', binary, '.')
    check('warm-run', work, binary, '21', expected='42')
    stock = path(commands['stock-version']['argv'][0])
    if not stock.is_absolute() or '..' in stock.parts or stock.is_relative_to(work) or stock.parts[-2:] != ('bin', 'go' + suffix):
        raise ValueError('invalid stock compiler path')
    pin = stock_version()
    check('stock-version', work, stock, 'version', expected=f'go version {pin} {target}')
    check('stock-compiler', work, stock, 'tool', 'compile', '-V', expected=f'compile version {pin}')
    check('stock-env', work, stock, 'env', 'GOROOT', 'GOHOSTOS', 'GOHOSTARCH',
          expected='\n'.join([str(stock.parents[1]), *target.split('/')]))
    ejected = work / ('ejected' + suffix)
    check('stock-build', language / 'out', stock, 'build', '-o', ejected, '.')
    check('stock-run', work, ejected, 'invalid', expected='parse error')


def plan_hosts() -> int:
    hosts = {target.replace('/', '_'): '' for target in TARGETS}
    entries = json.loads(os.environ['SDK_DEPOT_HOSTS'])
    if not isinstance(entries, list):
        raise TypeError('expected an SDK Depot host list')
    for entry in entries:
        if not isinstance(entry, dict) or not all(isinstance(entry.get(field), str) for field in ('system', 'arch', 'runner')):
            raise TypeError('invalid SDK Depot host entry')
        key = f"{entry['system']}_{entry['arch']}"
        runner = entry['runner']
        if key not in hosts or hosts[key] or not re.fullmatch(r'depot-[A-Za-z0-9._-]+', runner):
            raise ValueError(f'invalid or duplicate SDK host: {key}')
        hosts[key] = runner
    with Path(os.environ['GITHUB_OUTPUT']).open('a', encoding='utf-8') as output:
        print('hosts=' + json.dumps(hosts, sort_keys=True), file=output)
    return 0


def records(directory: Path | None) -> Iterator[tuple[str, tuple[str, str] | TypeError | ValueError | OSError]]:
    if directory is not None:
        if not directory.is_dir():
            raise ValueError(f'no receipt directory: {directory}')
        for source in sorted(directory.rglob('*.json')):
            try:
                raw = source.read_text(encoding='utf-8')
            except (OSError, UnicodeError) as error:
                yield '', error
            else:
                yield '', ('success', raw)
        return
    try:
        jobs = json.loads(os.environ['SDK_JOBS'])
        if not isinstance(jobs, dict):
            raise TypeError('invalid SDK jobs')
        plan = jobs.get('sdk-plan')
        if not isinstance(plan, dict) or not isinstance(plan.get('outputs'), dict):
            raise TypeError('invalid SDK runner plan')
        labels = plan['outputs'].get('hosts')
        if not isinstance(labels, str):
            raise TypeError('invalid SDK runner labels')
        hosts = json.loads(labels)
        if not isinstance(hosts, dict) or not all(isinstance(label, str) for label in hosts.values()):
            raise TypeError('invalid SDK runner labels')
        if plan.get('result') != 'success' or set(hosts) != {t.replace('/', '_') for t in TARGETS}:
            raise ValueError('missing or invalid SDK runner plan')
    except (TypeError, ValueError) as error:
        yield '', error
        return
    for target in sorted(TARGETS):
        name = 'sdk-' + target.replace('/', '-')
        if name not in jobs:
            yield target, ValueError(f'missing SDK job: {name}')
            continue
        job = jobs[name]
        if not isinstance(job, dict):
            yield target, TypeError(f'invalid SDK job: {name}')
            continue
        if 'result' not in job:
            yield target, ValueError(f'missing SDK job result: {name}')
            continue
        outputs = job.get('outputs', {})
        result = job['result']
        if not isinstance(outputs, dict) or not isinstance(result, str):
            yield target, TypeError(f'invalid SDK job outputs or result: {name}')
            continue
        raw = outputs.get('receipt', '')
        if not isinstance(raw, str):
            yield target, TypeError(f'invalid SDK receipt: {name}')
        elif hosts[target.replace('/', '_')]:
            yield target, (result, raw)
        elif result != 'skipped' or raw:
            yield target, ValueError(f'unexpected SDK job: {name}')


def unique_fields(pairs: list[tuple[str, object]]) -> dict[str, object]:
    fields = dict(pairs)
    if len(fields) != len(pairs):
        raise ValueError('duplicate SDK receipt field')
    return fields


def parse_receipt(raw: str, revision: str, assigned: str) -> Receipt:
    if not raw:
        raise ValueError('missing SDK receipt')
    receipt: Receipt = json.loads(raw, object_pairs_hook=unique_fields)
    target, mode, status = receipt['target'], receipt['mode'], receipt['status']
    if receipt['revision'] != revision or target not in TARGETS or status not in ('passed', 'failed'):
        raise ValueError('invalid revision, target or status')
    if mode not in ('native', 'emulation', 'inspection'):
        raise ValueError('invalid SDK execution mode')
    early = mode == 'inspection' and status == 'failed' and bool(receipt.get('stage'))
    if assigned:
        ext = 'zip' if assigned.startswith('windows/') else 'tar.gz'
        archive = f"logos-{os.environ['SDK_VERSION']}-{assigned.replace('/', '-')}.{ext}"
        if assigned != target or receipt['archive'] != archive or (mode != 'native' and not early):
            raise ValueError('wrong job, archive or execution mode')
    if not isinstance(receipt['host'], str) or not receipt['host'] or not isinstance(receipt['commands'], dict):
        raise ValueError('invalid host or command history')
    digest = receipt['sha256']
    if not (early and digest == '') and not re.fullmatch('[0-9a-f]{64}', digest):
        raise ValueError('invalid SDK archive digest')
    if not isinstance(receipt['archive'], str) or not receipt['archive']:
        raise ValueError('invalid SDK archive identity')
    extension = 'zip' if target.startswith('windows/') else 'tar.gz'
    ending = re.escape(target.replace('/', '-') + '.' + extension)
    if not re.fullmatch(r'logos-\d+\.\d+\.\d+-' + ending, receipt['archive']):
        raise ValueError('archive does not match SDK target')
    if not isinstance(receipt['failure'], str) or bool(receipt['failure']) != (status == 'failed'):
        raise ValueError('invalid SDK failure summary')
    if mode == 'native':
        validate_native(receipt)
    return receipt


def table(directory: Path | None, revision: str, evidence: Path) -> int:
    rows: dict[str, dict[str, object]] = {
        target: {'status': 'unverified', 'revision': revision, 'target': target}
        for target in sorted(TARGETS)
    }
    failed = False
    seen: set[tuple[str, str]] = set()
    for assigned, record in records(directory):
        try:
            if isinstance(record, (TypeError, ValueError, OSError)):
                raise record
            result, raw = record
            if assigned and not raw and result in ('skipped', 'cancelled', 'failure'):
                rows[assigned].update(job_result=result, failure='missing SDK receipt')
                failed = True
                continue
            receipt = parse_receipt(raw, revision, assigned)
            target, mode, status = receipt['target'], receipt['mode'], receipt['status']
            row = rows[target]
            if (target, mode) in seen:
                row.pop(mode, None)
                if mode == 'native':
                    row['status'] = 'failed'
                raise ValueError(f'duplicate SDK receipt for {target} {mode}')
            seen.add((target, mode))
            row[mode] = receipt
            if mode == 'native':
                row['status'] = status
            failed |= status == 'failed'
            if assigned:
                row['job_result'] = result
                if status == 'failed':
                    row['failure'] = receipt['failure']
                elif result != 'success':
                    raise ValueError(f'SDK job result: {result}')
        except (KeyError, IndexError, ValueError, TypeError, OSError) as error:
            failed = True
            print(f'invalid SDK receipt {assigned}: {error}', file=sys.stderr)
            if assigned:
                rows[assigned]['status'] = 'failed'
                rows[assigned]['failure'] = str(error)[:512]
    (evidence / 'sdk-table.json').write_text(json.dumps(rows, indent=2) + '\n', encoding='utf-8')
    return int(failed)


def record_failure(revision: str, evidence: Path) -> int:
    platform_key = os.environ['GITHUB_JOB'].removeprefix('sdk-')
    target = platform_key.replace('-', '/')
    ext = 'zip' if target.startswith('windows/') else 'tar.gz'
    report = initial_report(revision, f"logos-{os.environ['SDK_VERSION']}-{platform_key}.{ext}", target)
    stock = os.environ['SDK_STOCK_OUTCOME']
    stage = 'qualification' if stock == 'success' else 'install-stock'
    outcome = os.environ['SDK_QUALIFY_OUTCOME'] if stock == 'success' else stock
    report.update(stage=stage, failure=f'{stage}: {outcome} without a qualification report')
    report['commands'][stage] = {
        'argv': ['bash', '.github/scripts/install-ci-tool.sh', 'go'] if stage == 'install-stock' else
                ['bash', '.github/scripts/release-acceptance.sh', 'sdk', report['archive'],
                 'SHA256SUMS', target, '--release'],
        'cwd': str(Path.cwd()), 'exit_code': None, 'outcome': outcome,
        'stdout': '', 'stderr': '', 'seconds': None,
    }
    save(evidence, report)
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest='mode', required=True)
    sdk = commands.add_parser('sdk')
    sdk.add_argument('archive', type=Path)
    sdk.add_argument('sums', type=Path)
    sdk.add_argument('target', choices=sorted(TARGETS))
    sdk.add_argument('--release', action='store_true')
    inspect_cmd = commands.add_parser('sdk-inspect')
    inspect_cmd.add_argument('archive', type=Path)
    inspect_cmd.add_argument('sums', type=Path)
    inspect_cmd.add_argument('target', choices=sorted(TARGETS))
    commands.add_parser('sdk-failure')
    commands.add_parser('sdk-plan')
    inputs = commands.add_parser('sdk-table').add_mutually_exclusive_group(required=True)
    inputs.add_argument('directory', type=Path, nargs='?')
    inputs.add_argument('--jobs', action='store_true')
    args = parser.parse_args()
    revision = os.environ['TESTED_REVISION']
    if not re.fullmatch('[0-9a-f]{40}', revision):
        parser.error('expected a full tested revision')
    if args.mode == 'sdk-plan':
        return plan_hosts()
    evidence = Path(os.environ['RUNNER_TEMP']) / 'logos-release-sdk/evidence'
    evidence.mkdir(parents=True, exist_ok=True)
    if args.mode == 'sdk-failure':
        return record_failure(revision, evidence)
    if args.mode == 'sdk':
        return qualify(args, revision, evidence)
    if args.mode == 'sdk-inspect':
        return inspect_archive(args, revision, evidence)
    return table(args.directory, revision, evidence)


if __name__ == '__main__':
    try:
        raise SystemExit(main())
    except (OSError, ValueError, TypeError, KeyError, IndexError) as error:
        sys.exit(f'invalid SDK qualification input: {error}')
