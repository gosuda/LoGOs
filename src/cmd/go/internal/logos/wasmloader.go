// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import "cmd/go/internal/cfg"

const wasmLoaderText = `import "./wasm_exec.js";
export async function instantiateLogos(bytes, imports, {argv,env,exit}={}) {
 const go = new Go();
 go.argv = argv ?? go.argv;
 go.env = env ?? go.env;
 let exitCode;
 exit ??= go.exit;
 go.exit = c => exit(exitCode=c);
 const {instance} = await WebAssembly.instantiate(bytes, {...go.importObject,...imports});
 const w = instance.exports;
 const getMem = () => new Uint8Array((w.mem ?? w.memory).buffer);
 if (w.run) await Promise.race([go.run(instance),0]);
 const exports = {};
 for (const name in w) {
  const fn = w[name];
  if (typeof fn != "function" || /^(_|run$|resume$|getsp$)/.test(name)) continue;
  exports[name] = (...args) => {
   const held = [];
   try {
    const flat = args.flatMap((a) => {
     if (!ArrayBuffer.isView(a)) return [a];
     const v = new Uint8Array(a.buffer, a.byteOffset, a.byteLength);
     const p = w._logos_scratch_alloc(v.length) >>> 0;
     held.push([v, p]);
     getMem().set(v, p);
     return [p, v.length];
    });
    if (fn(...flat)) {
     const p = w._logos_errmsg_ptr() >>> 0;
     throw new Error(new TextDecoder().decode(getMem().subarray(p,p+w._logos_errmsg_len())));
    }
   } finally {
    for (const [v, p] of held) {
     v.set(getMem().subarray(p, p + v.length));
     w._logos_scratch_reset(p);
    }
   }
  };
 }
 return {instance,exports,get exitCode(){return exitCode}};
}
`

func init() {
	cfg.WasmLoader = wasmLoaderText
}
