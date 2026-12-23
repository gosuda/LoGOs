// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"go/importer"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestCppCodegenTypeCollisionAndDuplicateUnionVariants(t *testing.T) {
	const src = `package p

type Error struct {
	Code int32
}

type Email string
type Phone string

type Contact interface{}

type Node struct {
	Value int64
	Next  *Node
}

func MakeError(code int32) Error     { return Error{Code: code} }
func PickContact(raw string) Contact { return Email(raw) }
func EchoNode(n Node) Node           { return n }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	facts, err := parseLogosFacts([]byte("logos-facts 3\nopt Node FNext\nunionmember Contact 0000 example.com/p.Email\nunionmember Contact 0001 example.com/p.Phone\n"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, map[string]*logosPkgFacts{bound.Path(): facts}, "")
	if err != nil {
		t.Fatal(err)
	}
	art := generateCppBindings(s)
	hpp := string(art.Header)
	for _, want := range []string{
		"namespace logos::p {",
		"struct Error {",
		"struct Contact_Email {",
		"struct Contact_Phone {",
		"using Contact = std::variant<Contact_Email, Contact_Phone>;",
		"::logos::ffi::Box<Node> next{};",
	} {
		if !strings.Contains(hpp, want) {
			t.Errorf("C++ header missing %q:\n%s", want, hpp)
		}
	}
}

func TestCppSchemaRejectsRecursiveUnion(t *testing.T) {
	const src = `package p

type Node interface{}

type Leaf struct{ S string }

type Group struct{ Kids []Node }

func Echo(n Node) Node { return n }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	facts, err := parseLogosFacts([]byte("logos-facts 3\nunionmember Node 0000 example.com/p.Leaf\nunionmember Node 0001 example.com/p.Group\n"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, map[string]*logosPkgFacts{bound.Path(): facts}, "")
	if err != nil {
		t.Fatal(err)
	}
	err = validateCppSchema(s)
	if err == nil || !strings.Contains(err.Error(), "recursive closed union Node cannot be bound to C++") {
		t.Fatalf("validateCppSchema error = %v, want recursive union diagnostic", err)
	}
}

func TestCppCodegenCustomPrefixOwnsNamespaceLibraryAndToken(t *testing.T) {
	const src = `package client

import "context"

func Version() int32 { return 7 }
func WaitForCancel(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	sch, err := extractNativeSchema(bound, sourceImporter{imports, bound}, nil, "west")
	if err != nil {
		t.Fatal(err)
	}
	art := generateCppBindingsForTarget(sch, "linux")
	hpp := string(art.Header)
	for _, want := range []string{
		"namespace logos::west {",
		"bool owned_by(CancelFn cancel_fn) const noexcept",
		"token.owned_by(&cancel_token_fn)",
		"if (!detail::accepts_cancel_token(token))",
		"foreign cancellation token",
	} {
		if !strings.Contains(hpp, want) {
			t.Errorf("C++ header missing %q:\n%s", want, hpp)
		}
	}
	if sch.Library != "west" {
		t.Fatalf("custom-prefix library = %q, want west", sch.Library)
	}
	if !strings.Contains(string(art.PkgConfig), "Libs.private: -pthread -ldl") {
		t.Errorf("linux pkg-config metadata lacks static thread/loader flags:\n%s", art.PkgConfig)
	}
}

func runBindSubprocess(t *testing.T, dir, exe string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), exe, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s failed: %v\n%s", exe, strings.Join(args, " "), err, out)
	}
	return string(out)
}

func pkgConfigArgs(t *testing.T, dir, pcPath string, static bool) []string {
	t.Helper()
	args := []string{"--cflags", "--libs"}
	if static {
		args = append([]string{"--static"}, args...)
	}
	args = append(args, pcPath)
	out := runBindSubprocess(t, dir, "pkg-config", args...)
	return strings.Fields(out)
}

func TestEndToEndBindCppSharedAndStatic(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live C++20 cgo build test in -short mode")
	}
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveCGO(t)
	switch runtime.GOOS {
	case "linux", "darwin":
	default:
		t.Skipf("skipping live g++ test on %s", runtime.GOOS)
	}
	gxx, err := exec.LookPath("g++")
	if err != nil {
		gxx, err = exec.LookPath("clang++")
		if err != nil {
			t.Skip("neither g++ nor clang++ on PATH")
		}
	}
	logos := logosBinary(t)

	modDir := writeSampleLogosModule(t)
	sharedOut := filepath.Join(t.TempDir(), "cpp-shared")
	runBindSubprocess(t, modDir, logos, "bind", "-target", "cpp", "-format", "shared", "-o", sharedOut, ".")

	staticOut := filepath.Join(t.TempDir(), "cpp-static")
	runBindSubprocess(t, modDir, logos, "bind", "-target", "c++", "-format", "static", "-o", staticOut, ".")

	const cppDriver = `#include "logos_vault.hpp"
#include <cassert>
#include <chrono>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <string>
#include <thread>
#include <vector>

int main() {
	namespace v = logos::vault;

	// 1. Register-direct scalar fast-path & non-throwing Result<T> + exceptions.
	assert(v::fast_mul(6, 7) == 42);
	auto r_mul = v::try_fast_mul(-9, 5);
	assert(r_mul && r_mul.value() == -45);

	assert(std::fabs(v::safe_div(21.0, 2.0) - 10.5) < 1e-9);
	auto div_err = v::try_safe_div(1.0, 0.0);
	assert(!div_err && div_err.error().code == v::ErrorCode::GoError);
	assert(div_err.error().message.find("divide by zero") != std::string::npos);

	bool caught_go_err = false;
	try {
		(void)v::safe_div(1.0, 0.0);
	} catch (const v::GoError& e) {
		caught_go_err = (std::string(e.what()).find("divide by zero") != std::string::npos);
	}
	assert(caught_go_err);

	// 2. Panic safety -> PanicError across the FFI boundary.
	bool caught_panic = false;
	try {
		(void)v::trigger_panic("cpp20");
	} catch (const v::PanicError& e) {
		caught_panic = (std::string(e.what()).find("boom:cpp20") != std::string::npos);
	}
	assert(caught_panic);

	// 3. Move-only RAII Handle + ABA stale-handle safety.
	uint64_t stale_id = 0;
	{
		v::Vault vault = v::new_vault(100);
		assert(static_cast<bool>(vault));
		assert(vault.add(25) == 125);
		assert(vault.total() == 125);

		v::Vault moved = std::move(vault);
		assert(!static_cast<bool>(vault));
		assert(moved.add(5) == 130);
		stale_id = moved.raw_id();
		moved.close();
		assert(!static_cast<bool>(moved));
	}
	v::Vault forged(stale_id);
	auto stale_res = forged.try_total();
	assert(!stale_res && stale_res.error().code == v::ErrorCode::InvalidHandle);
	(void)forged.release();

	// 4. Multi-value structured bindings + zero-copy string_view / span<const uint8_t>.
	auto [left, rlen] = v::split_pair("alpha:bravo");
	assert(left == "alpha" && rlen == 5);

	std::vector<uint8_t> raw = {0x00, 0x0f, 0xf0, 0xff};
	std::vector<uint8_t> flipped = v::echo_bytes(raw);
	assert(flipped.size() == 4 && flipped[0] == 0xff && flipped[1] == 0xf0 && flipped[2] == 0x0f && flipped[3] == 0x00);

	// 5. LoGOs closed union -> std::variant<Approved, Rejected>.
	v::Decision d1 = v::evaluate(true, "tok-cpp");
	assert(std::holds_alternative<v::Approved>(d1));
	const auto& app = std::get<v::Approved>(d1);
	assert(app.token == "tok-cpp" && app.digest[0] == 10 && app.digest[3] == 40);

	v::Decision d2 = v::evaluate(false, "nope");
	assert(std::holds_alternative<v::Rejected>(d2));
	const auto& rej = std::get<v::Rejected>(d2);
	assert(rej.code == 403 && rej.reason == "denied:nope");

	// 6. Recursive value struct with Box<Node>, std::optional, std::map, std::vector (and deep copy!).
	v::Node leaf;
	leaf.label = "leaf";
	leaf.score = 1.5;

	v::Node root;
	root.label = "root";
	root.score = 9.5;
	root.tags = {{"env", 7}, {"tier", 2}};
	root.items = {"x", "y"};
	root.note = "memo";
	root.next = v::make_box<v::Node>(leaf);

	v::Node root_copy = root; // verifies Box<Node> deep-copy semantics
	root_copy.next->label = "mutated_copy_leaf";

	auto [cnt1, summary1] = v::summarize_tree(root);
	assert(cnt1 == 2 && summary1 == "root(memo)->leaf");
	auto [cnt2, summary2] = v::summarize_tree(root_copy);
	assert(cnt2 == 2 && summary2 == "root(memo)->mutated_copy_leaf");

	// 7. Cross-thread CancelToken cancellation.
	v::CancelToken tok = v::new_cancel_token();
	std::thread canceler([&tok]() {
		std::this_thread::sleep_for(std::chrono::milliseconds(30));
		tok.cancel();
	});
	auto wait_res = v::try_wait_for_cancel(tok);
	canceler.join();
	assert(!wait_res && wait_res.error().code == v::ErrorCode::GoError);

	// 8. C++20 range-for pull stream + iter.Seq2 error propagation + early break cleanup.
	int64_t sum = 0;
	for (int64_t sq : v::range_squares(4)) {
		sum += sq;
	}
	assert(sum == 30);

	v::CancelToken st_tok = v::new_cancel_token();
	std::vector<int32_t> seen;
	bool stream_failed = false;
	try {
		for (int32_t item : v::checked_count(st_tok, 5, 3)) {
			seen.push_back(item);
		}
	} catch (const v::GoError& e) {
		stream_failed = (std::string(e.what()).find("stopped at target") != std::string::npos);
	}
	assert(stream_failed && seen.size() == 2 && seen[0] == 10 && seen[1] == 20);

	std::puts("CPP20_BIND_OK");
	return 0;
}
`
	driverDir := t.TempDir()
	driverSrc := filepath.Join(driverDir, "main.cpp")
	if err := os.WriteFile(driverSrc, []byte(cppDriver), 0o666); err != nil {
		t.Fatal(err)
	}

	// Build & run against shared library (truly header-only: zero .c wrapper needed!).
	sharedBin := filepath.Join(driverDir, "test_cpp_shared")
	sharedLibDir := filepath.Join(sharedOut, "lib")
	rpathFlag := "-Wl,-rpath," + sharedLibDir
	runBindSubprocess(t, driverDir, gxx,
		"-std=c++20", "-Wall", "-Wextra", "-Werror", "-Wpedantic", "-O2",
		"-I", filepath.Join(sharedOut, "include"),
		driverSrc,
		"-L", sharedLibDir, "-llogosvault", rpathFlag, "-pthread",
		"-o", sharedBin,
	)
	outShared := runBindSubprocess(t, driverDir, sharedBin)
	if !strings.Contains(outShared, "CPP20_BIND_OK") {
		t.Fatalf("unexpected shared C++ output: %q", outShared)
	}

	cc, err := exec.LookPath("cc")
	if err != nil {
		cc, err = exec.LookPath("gcc")
		if err != nil {
			t.Skip("no C compiler on PATH")
		}
	}
	const cDriver = `#include "logos_vault.h"
#include <assert.h>
#include <stdint.h>

int main(void) {
	logos_vault_error_t err = {0};
	int64_t prod = 0;
	assert(logos_vault_fast_mul(6, 7, &prod, &err) == LOGOS_VAULT_OK);
	assert(prod == 42);
	return 0;
}
`
	cDriverSrc := filepath.Join(driverDir, "companion.c")
	if err := os.WriteFile(cDriverSrc, []byte(cDriver), 0o666); err != nil {
		t.Fatal(err)
	}
	cBin := filepath.Join(driverDir, "test_companion_c")
	runBindSubprocess(t, driverDir, cc,
		"-Wall", "-Wextra", "-Werror", "-O2",
		"-I", filepath.Join(sharedOut, "include"),
		cDriverSrc,
		"-L", sharedLibDir, "-llogosvault", rpathFlag, "-pthread",
		"-o", cBin,
	)
	if out := runBindSubprocess(t, driverDir, cBin); out != "" {
		t.Fatalf("unexpected companion C output: %q", out)
	}

	// Build & run against the static archive using only the emitted pkg-config metadata.
	staticBin := filepath.Join(driverDir, "test_cpp_static")
	staticArgs := []string{
		"-std=c++20", "-Wall", "-Wextra", "-Werror", "-Wpedantic", "-O2",
		driverSrc,
	}
	if _, err := exec.LookPath("pkg-config"); err == nil {
		staticArgs = append(staticArgs, pkgConfigArgs(t, driverDir, filepath.Join(staticOut, "pkgconfig", "logos_vault-cpp.pc"), true)...)
	} else {
		staticArgs = append(staticArgs,
			"-I", filepath.Join(staticOut, "include"),
			filepath.Join(staticOut, "lib", "liblogosvault.a"),
			"-pthread",
		)
		if runtime.GOOS == "linux" {
			staticArgs = append(staticArgs, "-ldl")
		}
	}
	staticArgs = append(staticArgs, "-o", staticBin)
	runBindSubprocess(t, driverDir, gxx, staticArgs...)
	outStatic := runBindSubprocess(t, driverDir, staticBin)
	if !strings.Contains(outStatic, "CPP20_BIND_OK") {
		t.Fatalf("unexpected static C++ output: %q", outStatic)
	}
}

func TestEndToEndCppIndependentLibraries(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live independent C++ library test in -short mode")
	}
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveCGO(t)
	switch runtime.GOOS {
	case "linux", "darwin":
	default:
		t.Skipf("skipping live g++ test on %s", runtime.GOOS)
	}
	gxx, err := exec.LookPath("g++")
	if err != nil {
		gxx, err = exec.LookPath("clang++")
		if err != nil {
			t.Skip("neither g++ nor clang++ on PATH")
		}
	}
	logos := logosBinary(t)

	writeClientModule := func(version int32) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/client\n\ngo 1.27\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		src := `package client

import "context"

func Version() int32 { return ` + strconv.FormatInt(int64(version), 10) + ` }
func WaitForCancel(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
`
		if err := os.WriteFile(filepath.Join(dir, "client.go"), []byte(src), 0o666); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	westDir := writeClientModule(1)
	eastDir := writeClientModule(2)
	outRoot := t.TempDir()
	westOut := filepath.Join(outRoot, "west")
	eastOut := filepath.Join(outRoot, "east")
	runBindSubprocess(t, westDir, logos, "bind", "-target", "cpp", "-format", "shared", "-prefix", "west", "-o", westOut, ".")
	runBindSubprocess(t, eastDir, logos, "bind", "-target", "cpp", "-format", "shared", "-prefix", "east", "-o", eastOut, ".")

	driverDir := t.TempDir()
	writeDriver := func(name, content string) string {
		t.Helper()
		path := filepath.Join(driverDir, name)
		if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
		return path
	}
	westSrc := writeDriver("west.cpp", `#include "west.hpp"
#include <cstdint>
int32_t west_version() { return logos::west::version(); }
`)
	eastSrc := writeDriver("east.cpp", `#include "east.hpp"
#include <cstdint>
int32_t east_version() { return logos::east::version(); }
`)
	mainSrc := writeDriver("main.cpp", `#include "west.hpp"
#include "east.hpp"
#include <cassert>
#include <cstdint>

int32_t west_version();
int32_t east_version();

int main() {
	assert(west_version() == 1);
	assert(east_version() == 2);
	auto tok = logos::west::new_cancel_token();
	auto foreign = logos::east::try_wait_for_cancel(tok);
	assert(!foreign);
	assert(foreign.error().code == logos::east::ErrorCode::InvalidHandle);
	return 0;
}
`)
	westObj := filepath.Join(driverDir, "west.o")
	eastObj := filepath.Join(driverDir, "east.o")
	runBindSubprocess(t, driverDir, gxx, "-std=c++20", "-Wall", "-Wextra", "-Werror", "-O0", "-I", filepath.Join(westOut, "include"), "-c", westSrc, "-o", westObj)
	runBindSubprocess(t, driverDir, gxx, "-std=c++20", "-Wall", "-Wextra", "-Werror", "-O0", "-I", filepath.Join(eastOut, "include"), "-c", eastSrc, "-o", eastObj)
	bin := filepath.Join(driverDir, "independent")
	runBindSubprocess(t, driverDir, gxx,
		"-std=c++20", "-Wall", "-Wextra", "-Werror", "-O0",
		"-I", filepath.Join(westOut, "include"), "-I", filepath.Join(eastOut, "include"),
		mainSrc, westObj, eastObj,
		"-L", filepath.Join(westOut, "lib"), "-lwest",
		"-L", filepath.Join(eastOut, "lib"), "-least",
		"-Wl,-rpath,"+filepath.Join(westOut, "lib"), "-Wl,-rpath,"+filepath.Join(eastOut, "lib"),
		"-pthread", "-o", bin,
	)
	if out := runBindSubprocess(t, driverDir, bin); out != "" {
		t.Fatalf("unexpected independent library output: %q", out)
	}
}
