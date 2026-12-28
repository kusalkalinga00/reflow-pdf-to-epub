// pdfhost.js: runs the PDFium WebAssembly module on the JS engine and exposes
// it to the Go extraction pipeline through the pdfhost imports. It has no Node
// or DOM dependencies, so the web worker and the Node parity test share it.

const VALTYPE_I32 = 0x7f;
const VALTYPE_I64 = 0x7e;
const VALTYPE_F32 = 0x7d;
const VALTYPE_F64 = 0x7c;

function isValueType(t) {
	return t === VALTYPE_I32 || t === VALTYPE_I64 || t === VALTYPE_F32 || t === VALTYPE_F64;
}

// readExportSignatures parses the wasm binary's type, import, function and
// export sections to recover each function export's parameter and result
// types. WebAssembly.Module does not expose function signatures, and the host
// must marshal Go stack slots with the exact typed values PDFium expects.
export function readExportSignatures(bytes) {
	const decoder = new TextDecoder("utf-8");
	const state = { pos: 0 };
	const u32 = () => {
		let result = 0;
		let shift = 0;
		for (;;) {
			if (state.pos >= bytes.length) throw new Error("truncated wasm LEB128");
			const b = bytes[state.pos++];
			result += (b & 0x7f) * 2 ** shift;
			if ((b & 0x80) === 0) return result;
			shift += 7;
			if (shift > 35) throw new Error("invalid wasm LEB128");
		}
	};
	const u8 = () => {
		if (state.pos >= bytes.length) throw new Error("truncated wasm binary");
		return bytes[state.pos++];
	};
	const str = () => {
		const n = u32();
		if (state.pos + n > bytes.length) throw new Error("truncated wasm string");
		const s = decoder.decode(bytes.subarray(state.pos, state.pos + n));
		state.pos += n;
		return s;
	};
	const valueTypes = () => {
		const n = u32();
		const out = new Array(n);
		for (let i = 0; i < n; i++) {
			const t = u8();
			if (!isValueType(t)) throw new Error(`unsupported wasm value type 0x${t.toString(16)}`);
			out[i] = t;
		}
		return out;
	};
	const limits = () => {
		const flags = u32();
		u32(); // min
		if (flags & 0x01) u32(); // max
	};

	if (bytes.length < 8 || bytes[0] !== 0x00 || bytes[1] !== 0x61 || bytes[2] !== 0x73 || bytes[3] !== 0x6d) {
		throw new Error("not a wasm binary");
	}
	state.pos = 8;

	const types = [];
	const importedTypes = [];
	const functionTypes = [];
	const signatures = {};

	while (state.pos < bytes.length) {
		const id = u8();
		const size = u32();
		const end = state.pos + size;
		if (end > bytes.length) throw new Error("truncated wasm section");
		if (id === 1) {
			const count = u32();
			for (let i = 0; i < count; i++) {
				if (u8() !== 0x60) throw new Error("unsupported wasm type form");
				const params = valueTypes();
				const results = valueTypes();
				types.push({ params, results });
			}
		} else if (id === 2) {
			const count = u32();
			for (let i = 0; i < count; i++) {
				str(); // module
				str(); // name
				const kind = u8();
				if (kind === 0) {
					importedTypes.push(u32());
				} else if (kind === 1) {
					u8(); // element type
					limits();
				} else if (kind === 2) {
					limits();
				} else if (kind === 3) {
					u8(); // value type
					u8(); // mutability
				} else if (kind === 4) {
					u8(); // attribute
					u32(); // type index
				} else {
					throw new Error(`unsupported wasm import kind ${kind}`);
				}
			}
		} else if (id === 3) {
			const count = u32();
			for (let i = 0; i < count; i++) functionTypes.push(u32());
		} else if (id === 7) {
			const count = u32();
			for (let i = 0; i < count; i++) {
				const name = str();
				const kind = u8();
				const index = u32();
				if (kind === 0) {
					const typeIndex = index < importedTypes.length ? importedTypes[index] : functionTypes[index - importedTypes.length];
					const type = types[typeIndex];
					if (!type) throw new Error(`missing type for export ${name}`);
					signatures[name] = { params: type.params.slice(), results: type.results.slice() };
				}
			}
		}
		state.pos = end;
	}
	return signatures;
}

function errnoWasI(name) {
	switch (name) {
	case "fd_close":
	case "fd_sync":
	case "fd_fdstat_set_flags":
		return () => 0;
	case "path_open":
	case "path_filestat_get":
	case "path_unlink_file":
	case "path_remove_directory":
		// No file system is exposed to PDFium. The whole document is passed as
		// memory, so any file access is a bug or a hidden dependency; make it
		// fail as a missing path rather than reaching the host's disk.
		return () => 44; // ENOENT
	case "environ_get":
	case "environ_sizes_get":
	case "clock_time_get":
	case "proc_exit":
	case "emscripten_notify_memory_growth":
		throw new Error(`internal WASI import reached helper: ${name}`);
	default:
		// fd_read, fd_write, fd_fdstat_get, fd_filestat_get, fd_fdstat_set_size,
		// fd_seek, fd_readdir, fd_prestat_get and fd_prestat_dir_name all refer
		// to descriptors a browser worker never has.
		return () => 8; // EBADF
	}
}

export class PdfHost {
	constructor(wasmBytes, module) {
		if (!(wasmBytes instanceof Uint8Array)) throw new TypeError("pdfhost: wasm bytes must be a Uint8Array");
		this.module = module ?? new WebAssembly.Module(wasmBytes);
		if (!(this.module instanceof WebAssembly.Module)) {
			throw new TypeError("pdfhost: module must be a WebAssembly.Module");
		}

		this.signatures = readExportSignatures(wasmBytes);
		this.poisoned = false;
		this.trap = null;
		this.functions = [];
		this.functionIndexes = new Map();
		this.goExports = null;

		this._goBuffer = null;
		this._goView = null;
		this._goBytes = null;
		this._goLength = 0;
		this._pdfBuffer = null;
		this._pdfBytes = null;
		this._pdfLength = 0;

		this.imports = this._buildImports(this.module);
		this.instance = new WebAssembly.Instance(this.module, this.imports);
		this.exports = this.instance.exports;

		if (!(this.exports.memory instanceof WebAssembly.Memory)) {
			throw new Error("pdfhost: pdfium module does not export memory");
		}
		this._pdfRefresh();
	}

	// attachGo connects the Go application's exported memory, which the host
	// reads and writes on behalf of the pdfhost imports.
	attachGo(goExports) {
		if (!goExports || !(goExports.mem instanceof WebAssembly.Memory)) {
			throw new Error("pdfhost: Go application does not export memory as mem");
		}
		this.goExports = goExports;
		this._goBuffer = null;
		this._goView = null;
		this._goBytes = null;
		this._goLength = 0;
		this._goRefresh();
	}

	_goRefresh() {
		const buffer = this.goExports.mem.buffer;
		if (buffer !== this._goBuffer) {
			this._goBuffer = buffer;
			this._goView = new DataView(buffer);
			this._goBytes = new Uint8Array(buffer);
			this._goLength = buffer.byteLength;
		}
	}

	_pdfRefresh() {
		const buffer = this.exports.memory.buffer;
		if (buffer !== this._pdfBuffer) {
			this._pdfBuffer = buffer;
			this._pdfBytes = new Uint8Array(buffer);
			this._pdfLength = buffer.byteLength;
		}
	}

	// _pdfView refreshes the pdfium memory's views and returns a DataView.
	_pdfView() {
		this._pdfRefresh();
		return this._pdfDataView();
	}

	_pdfDataView() {
		// Views are recreated together in _pdfRefresh; keep a DataView alongside
		// the byte view lazily because WASI calls are rare.
		if (this._pdfViewBuffer !== this._pdfBuffer) {
			this._pdfViewBuffer = this._pdfBuffer;
			this._pdfViewData = new DataView(this._pdfBuffer);
		}
		return this._pdfViewData;
	}

	markPoisoned(err) {
		if (!this.poisoned) {
			this.poisoned = true;
			this.trap = err;
		}
	}

	_buildImports(module) {
		const declared = WebAssembly.Module.imports(module);
		const imports = {};
		const seen = new Set();
		for (const imp of declared) {
			if (imp.kind !== "function") {
				throw new Error(`pdfhost: unsupported import kind ${imp.kind} ${imp.module}.${imp.name}`);
			}
			if (imp.module !== "wasi_snapshot_preview1" && imp.module !== "env") {
				throw new Error(`pdfhost: unsupported import module ${imp.module}`);
			}
			const key = `${imp.module}.${imp.name}`;
			if (seen.has(key)) throw new Error(`pdfhost: duplicate import ${key}`);
			seen.add(key);
			(imports[imp.module] ??= {})[imp.name] = this._makeImport(imp.module, imp.name);
		}
		return imports;
	}

	_makeImport(moduleName, name) {
		const host = this;
		if (moduleName === "env") {
			if (name === "emscripten_notify_memory_growth") {
				return () => 0;
			}
			// Every callback import would let PDFium call back into the host for
			// features this build does not support. They must never run silently.
			return () => {
				const err = new Error(`pdfhost: PDFium callback ${name} is not supported`);
				host.markPoisoned(err);
				throw err;
			};
		}

		switch (name) {
		case "environ_sizes_get":
			return (countPtr, sizePtr) => {
				if (host.poisoned) return 8;
				const view = host._pdfView();
				const cp = countPtr >>> 0;
				const sp = sizePtr >>> 0;
				host._checkPdf(cp, 4);
				host._checkPdf(sp, 4);
				view.setUint32(cp, 0, true);
				view.setUint32(sp, 0, true);
				return 0;
			};
		case "environ_get":
			return () => (host.poisoned ? 8 : 0);
		case "clock_time_get":
			return (_clockId, _precision, outPtr) => {
				if (host.poisoned) return 8;
				const view = host._pdfView();
				const p = outPtr >>> 0;
				host._checkPdf(p, 8);
				view.setBigUint64(p, BigInt(Math.round(performance.now() * 1e6)), true);
				return 0;
			};
		case "proc_exit":
			return (code) => {
				const err = new Error(`pdfhost: PDFium exited with code ${code}`);
				host.markPoisoned(err);
				throw err;
			};
		}

		const errno = errnoWasI(name);
		if (errno) return errno;
		throw new Error(`pdfhost: unsupported WASI import ${name}`);
	}

	_checkPdf(offset, length) {
		if (offset + length > this._pdfLength) {
			const err = new RangeError("pdfhost: pdfium memory access out of bounds");
			this.markPoisoned(err);
			throw err;
		}
	}

	_checkGo(offset, length) {
		if (!this.goExports || offset + length > this._goLength) {
			const err = new RangeError("pdfhost: Go memory access out of bounds");
			this.markPoisoned(err);
			throw err;
		}
	}

	// The pdfhost imports follow. Each treats pointer arguments as unsigned,
	// bounds-checks every access, and fails after a trap instead of continuing
	// against a wedged instance.
	importLookup(ptr, length) {
		if (this.poisoned) return -1;
		const p = ptr >>> 0;
		const n = length >>> 0;
		this._goRefresh();
		try {
			this._checkGo(p, n);
		} catch {
			return -1;
		}
		const name = new TextDecoder("utf-8").decode(this._goBytes.subarray(p, p + n));
		const fn = this.exports[name];
		if (typeof fn !== "function") return -1;
		const signature = this.signatures[name];
		if (!signature) throw new Error(`pdfhost: missing signature for export ${name}`);
		let index = this.functionIndexes.get(name);
		if (index === undefined) {
			index = this.functions.length;
			this.functions.push({ fn, params: signature.params, results: signature.results });
			this.functionIndexes.set(name, index);
		}
		return index;
	}

	importParams(index) {
		if (this.poisoned) return -1;
		if (!Number.isInteger(index) || index < 0 || index >= this.functions.length) {
			const err = new Error(`pdfhost: unknown function index ${index}`);
			this.markPoisoned(err);
			throw err;
		}
		return this.functions[index].params.length;
	}

	importSize() {
		if (this.poisoned) return 0;
		this._pdfRefresh();
		return this._pdfLength >>> 0;
	}

	importCall(index, stackPtr) {
		if (this.poisoned) return 1;
		if (!Number.isInteger(index) || index < 0 || index >= this.functions.length) {
			this.markPoisoned(new Error(`pdfhost: unknown function index ${index}`));
			return 1;
		}
		const { fn, params, results } = this.functions[index];
		const p = stackPtr >>> 0;

		this._goRefresh();
		if (p + 8 * params.length > this._goLength) {
			this.markPoisoned(new RangeError("pdfhost: argument stack out of bounds"));
			return 1;
		}

		const view = this._goView;
		const args = new Array(params.length);
		for (let k = 0; k < params.length; k++) {
			const off = p + 8 * k;
			switch (params[k]) {
			case VALTYPE_I32:
				args[k] = view.getInt32(off, true);
				break;
			case VALTYPE_I64:
				args[k] = view.getBigInt64(off, true);
				break;
			case VALTYPE_F32:
				args[k] = view.getFloat32(off, true);
				break;
			case VALTYPE_F64:
				args[k] = view.getFloat64(off, true);
				break;
			}
		}

		let result;
		try {
			result = fn(...args);
		} catch (err) {
			this.markPoisoned(err);
			return 1;
		}

		// A PDFium call can grow its memory, and a callback can grow Go's
		// memory. Refresh both views before touching the result stack.
		this._goRefresh();
		this._pdfRefresh();
		if (p + 8 * Math.max(results.length, 1) > this._goLength) {
			this.markPoisoned(new RangeError("pdfhost: result stack out of bounds"));
			return 1;
		}
		const out = this._goView;
		if (results.length === 0) return 0;
		for (let k = 0; k < results.length; k++) {
			const value = results.length === 1 ? result : result[k];
			this._writeResult(out, p + 8 * k, results[k], value);
		}
		return 0;
	}

	_writeResult(view, offset, type, value) {
		switch (type) {
		case VALTYPE_I32:
			view.setUint32(offset, Number(value) >>> 0, true);
			view.setUint32(offset + 4, 0, true);
			break;
		case VALTYPE_I64:
			view.setBigInt64(offset, value, true);
			break;
		case VALTYPE_F32:
			view.setFloat32(offset, value, true);
			view.setUint32(offset + 4, 0, true);
			break;
		case VALTYPE_F64:
			view.setFloat64(offset, value, true);
			break;
		}
	}

	importRead(pdfOffset, goPtr, length) {
		if (this.poisoned) return 1;
		const o = pdfOffset >>> 0;
		const p = goPtr >>> 0;
		const n = length >>> 0;
		this._pdfRefresh();
		this._goRefresh();
		if (o + n > this._pdfLength || p + n > this._goLength) {
			this.markPoisoned(new RangeError("pdfhost: read out of bounds"));
			return 1;
		}
		if (n !== 0) {
			this._goBytes.set(this._pdfBytes.subarray(o, o + n), p);
		}
		return 0;
	}

	importWrite(pdfOffset, goPtr, length) {
		if (this.poisoned) return 1;
		const o = pdfOffset >>> 0;
		const p = goPtr >>> 0;
		const n = length >>> 0;
		this._pdfRefresh();
		this._goRefresh();
		if (o + n > this._pdfLength || p + n > this._goLength) {
			this.markPoisoned(new RangeError("pdfhost: write out of bounds"));
			return 1;
		}
		if (n !== 0) {
			this._pdfBytes.set(this._goBytes.subarray(p, p + n), o);
		}
		return 0;
	}
}

// createPdfHost builds the pdfhost object and its import table in one step.
export function createPdfHost(wasmBytes, module) {
	const host = new PdfHost(wasmBytes, module);
	host.imports.pdfhost = {
		lookup: (p, n) => host.importLookup(p, n),
		params: (i) => host.importParams(i),
		call: (i, p) => host.importCall(i, p),
		size: () => host.importSize(),
		read: (o, p, n) => host.importRead(o, p, n),
		write: (o, p, n) => host.importWrite(o, p, n),
	};
	return host;
}
