// pdfhost.js: runs the PDFium WebAssembly module on the JS engine and exposes
// it to the Go extraction pipeline through the pdfhost imports. It has no Node
// or DOM dependencies, so the web worker and the Node parity test share it.

const VALTYPE_I32 = 0x7f;
const VALTYPE_I64 = 0x7e;
const VALTYPE_F32 = 0x7d;
const VALTYPE_F64 = 0x7c;
const MAX_BITMAP_BYTES = 0x7fffffff;
const decoder = new TextDecoder("utf-8");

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
		throw new Error(`internal WASI import reached helper: ${name}`);
	default:
		// fd_read, fd_write, fd_fdstat_get, fd_filestat_get, fd_fdstat_set_size,
		// fd_seek, fd_readdir, fd_prestat_get and fd_prestat_dir_name all refer
		// to descriptors a browser worker never has.
		return () => 8; // EBADF
	}
}

export class PdfHost {
	constructor(signatures, module) {
		if (!signatures || typeof signatures !== "object") {
			throw new TypeError("pdfhost: signatures must be an object");
		}
		if (!(module instanceof WebAssembly.Module)) {
			throw new TypeError("pdfhost: module must be a WebAssembly.Module");
		}
		this.signatures = signatures;
		this.module = module;
		this._args = [];
		this.poisoned = false;
		this.trap = null;
		this.functions = [];
		this.functionIndexes = new Map();
		this.goExports = null;
		this._goMemory = null;

		this._goBuffer = null;
		this._goView = null;
		this._goBytes = null;
		this._goLength = 0;
		this._pdfBuffer = null;
		this._pdfBytes = null;
		this._pdfLength = 0;
		this._pdfViewBuffer = null;
		this._pdfViewData = null;

		this.imports = this._buildImports(this.module);
		this.instance = new WebAssembly.Instance(this.module, this.imports);
		this.exports = this.instance.exports;

		if (!(this.exports.memory instanceof WebAssembly.Memory)) {
			throw new Error("pdfhost: pdfium module does not export memory");
		}
		this._pdfMemory = this.exports.memory;
		this._pdfRefresh();
	}

	// attachGo connects the Go application's exported memory, which the host
	// reads and writes on behalf of the pdfhost imports.
	attachGo(goExports) {
		if (!goExports || !(goExports.mem instanceof WebAssembly.Memory)) {
			throw new Error("pdfhost: Go application does not export memory as mem");
		}
		this.goExports = goExports;
		this._goMemory = goExports.mem;
		this._goBuffer = null;
		this._goView = null;
		this._goBytes = null;
		this._goLength = 0;
		this._goRefresh();
	}

	_goRefresh() {
		const buffer = this._goMemory.buffer;
		if (buffer !== this._goBuffer) {
			this._goBuffer = buffer;
			this._goView = new DataView(buffer);
			this._goBytes = new Uint8Array(buffer);
			this._goLength = buffer.byteLength;
		}
	}

	_pdfRefresh() {
		const buffer = this._pdfMemory.buffer;
		if (buffer !== this._pdfBuffer) {
			this._pdfBuffer = buffer;
			this._pdfBytes = new Uint8Array(buffer);
			this._pdfLength = buffer.byteLength;
			this._pdfViewBuffer = null;
			this._pdfViewData = null;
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
		if (!this._goMemory || offset + length > this._goLength) {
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
		this._checkGo(p, n);
		const name = decoder.decode(this._goBytes.subarray(p, p + n));
		const fn = this.exports[name];
		if (typeof fn !== "function") return -1;
		const signature = this.signatures[name];
		if (!signature) throw new Error(`pdfhost: missing signature for export ${name}`);
		let index = this.functionIndexes.get(name);
		if (index === undefined) {
			index = this.functions.length;
			let zeroCheck = 0;
			switch (name) {
			case "malloc":
				zeroCheck = 1;
				break;
			case "calloc":
				zeroCheck = 2;
				break;
			case "realloc":
				zeroCheck = 3;
				break;
			case "FPDFBitmap_Create":
			case "FPDFBitmap_CreateEx":
				zeroCheck = 4;
				break;
			}
			this.functions.push({
				name,
				fn,
				params: signature.params,
				results: signature.results,
				zeroCheck,
			});
			this.functionIndexes.set(name, index);
		}
		return index;
	}

	importParams(index) {
		if (this.poisoned) return -1;
		if (index < 0 || index >= this.functions.length) {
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
		if (index < 0 || index >= this.functions.length) {
			this.markPoisoned(new Error(`pdfhost: unknown function index ${index}`));
			return 1;
		}
		const entry = this.functions[index];
		const fn = entry.fn;
		const params = entry.params;
		const results = entry.results;
		const p = stackPtr >>> 0;

		let buffer = this._goMemory.buffer;
		if (buffer !== this._goBuffer) {
			this._goBuffer = buffer;
			this._goView = new DataView(buffer);
			this._goBytes = new Uint8Array(buffer);
			this._goLength = buffer.byteLength;
		}
		if (p + (params.length << 3) > this._goLength) {
			this.markPoisoned(new RangeError("pdfhost: argument stack out of bounds"));
			return 1;
		}

		const view = this._goView;
		const args = this._args;
		args.length = params.length;
		for (let k = 0; k < params.length; k++) {
			const off = p + (k << 3);
			const type = params[k];
			args[k] = type === VALTYPE_I32
				? view.getInt32(off, true)
				: type === VALTYPE_I64
					? view.getBigInt64(off, true)
					: type === VALTYPE_F32
						? view.getFloat32(off, true)
						: view.getFloat64(off, true);
		}

		let result;
		try {
			result = fn(...args);
		} catch (err) {
			this.markPoisoned(err);
			return 1;
		}

		if (result === 0) {
			const zeroCheck = entry.zeroCheck;
			if (zeroCheck !== 0) {
				let failed;
				if (zeroCheck === 4) {
					// Both bitmap calls take width and height first and use at most
					// four bytes a pixel. One block cannot pass 2 GiB, so a bigger
					// bitmap is a page region too large to draw, an ordinary error
					// the pipeline skips. Below that, null means out of memory.
					const bytes = args[0] * args[1] * 4;
					failed = args[0] > 0 && args[1] > 0 && bytes <= MAX_BITMAP_BYTES;
				} else if (zeroCheck === 1) {
					failed = args[0] !== 0;
				} else if (zeroCheck === 2) {
					failed = args[0] !== 0 && args[1] !== 0;
				} else {
					failed = args[1] !== 0;
				}
				if (failed) {
					this.markPoisoned(new Error(`pdfhost: PDFium ${entry.name} returned null`));
					return 1;
				}
			}
		}

		// A PDFium call can grow its memory; views are refreshed lazily before
		// any later access. Go memory must be refreshed before writing results.
		buffer = this._goMemory.buffer;
		if (buffer !== this._goBuffer) {
			this._goBuffer = buffer;
			this._goView = new DataView(buffer);
			this._goBytes = new Uint8Array(buffer);
			this._goLength = buffer.byteLength;
		}
		if (results.length === 0) return 0;
		if (p + (results.length << 3) > this._goLength) {
			this.markPoisoned(new RangeError("pdfhost: result stack out of bounds"));
			return 1;
		}
		const out = this._goView;
		if (results.length === 1) {
			const type = results[0];
			if (type === VALTYPE_I32) {
				out.setUint32(p, result >>> 0, true);
				out.setUint32(p + 4, 0, true);
			} else if (type === VALTYPE_I64) {
				out.setBigInt64(p, result, true);
			} else if (type === VALTYPE_F32) {
				out.setFloat32(p, result, true);
				out.setUint32(p + 4, 0, true);
			} else if (type === VALTYPE_F64) {
				out.setFloat64(p, result, true);
			}
			return 0;
		}
		for (let k = 0; k < results.length; k++) {
			this._writeResult(out, p + (k << 3), results[k], result[k]);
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
		let buffer = this._pdfMemory.buffer;
		if (buffer !== this._pdfBuffer) {
			this._pdfBuffer = buffer;
			this._pdfBytes = new Uint8Array(buffer);
			this._pdfLength = buffer.byteLength;
			this._pdfViewBuffer = null;
			this._pdfViewData = null;
		}
		buffer = this._goMemory.buffer;
		if (buffer !== this._goBuffer) {
			this._goBuffer = buffer;
			this._goView = new DataView(buffer);
			this._goBytes = new Uint8Array(buffer);
			this._goLength = buffer.byteLength;
		}
		if (o + n > this._pdfLength || p + n > this._goLength) {
			this.markPoisoned(new RangeError("pdfhost: read out of bounds"));
			return 1;
		}
		const go = this._goBytes;
		const pdf = this._pdfBytes;
		// Small reads dominate PDFium boundary traffic; a byte loop avoids the
		// subarray allocation and was faster than set() up to 32 bytes.
		if (n <= 32) {
			for (let k = 0; k < n; k++) go[p + k] = pdf[o + k];
		} else {
			go.set(pdf.subarray(o, o + n), p);
		}
		return 0;
	}

	importWrite(pdfOffset, goPtr, length) {
		if (this.poisoned) return 1;
		const o = pdfOffset >>> 0;
		const p = goPtr >>> 0;
		const n = length >>> 0;
		let buffer = this._pdfMemory.buffer;
		if (buffer !== this._pdfBuffer) {
			this._pdfBuffer = buffer;
			this._pdfBytes = new Uint8Array(buffer);
			this._pdfLength = buffer.byteLength;
			this._pdfViewBuffer = null;
			this._pdfViewData = null;
		}
		buffer = this._goMemory.buffer;
		if (buffer !== this._goBuffer) {
			this._goBuffer = buffer;
			this._goView = new DataView(buffer);
			this._goBytes = new Uint8Array(buffer);
			this._goLength = buffer.byteLength;
		}
		if (o + n > this._pdfLength || p + n > this._goLength) {
			this.markPoisoned(new RangeError("pdfhost: write out of bounds"));
			return 1;
		}
		const go = this._goBytes;
		const pdf = this._pdfBytes;
		// Same small-copy fast path as importRead.
		if (n <= 32) {
			for (let k = 0; k < n; k++) pdf[o + k] = go[p + k];
		} else {
			pdf.set(go.subarray(p, p + n), o);
		}
		return 0;
	}
}

// createPdfHost builds the pdfhost object and its import table in one step.
export function createPdfHost(signatures, module) {
	const host = new PdfHost(signatures, module);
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
