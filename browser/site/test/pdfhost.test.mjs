// Unit tests for the PDFium host bridge's memory views and bounds handling.
import test from "node:test";
import assert from "node:assert/strict";
import { createPdfHost } from "../pdfhost.js";

// A valid wasm module exporting one memory named "memory".
const memoryModule = new WebAssembly.Module(new Uint8Array([
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
	0x05, 0x03, 0x01, 0x00, 0x01,
	0x07, 0x0a, 0x01, 0x06,
	0x6d, 0x65, 0x6d, 0x6f, 0x72, 0x79,
	0x02, 0x00,
]));

function newHost() {
	const host = createPdfHost({}, memoryModule);
	host.attachGo({ mem: new WebAssembly.Memory({ initial: 1 }) });
	return host;
}

test("pdfhost resets the cached DataView when PDFium memory grows", () => {
	const host = newHost();
	const before = host._pdfView();
	const oldBuffer = before.buffer;
	host.exports.memory.grow(1);
	assert.notEqual(host.exports.memory.buffer, oldBuffer);

	host._pdfRefresh();
	assert.equal(host._pdfViewBuffer, null);
	assert.equal(host._pdfViewData, null);

	const after = host._pdfView();
	assert.equal(after.buffer, host.exports.memory.buffer);
	assert.notEqual(after, before);

	// The inlined refresh used by importRead/importWrite must reset it too.
	host.exports.memory.grow(1);
	assert.ok(host._pdfView() !== null);
	host.exports.memory.grow(1);
	host.importRead(0x30000, 0, 1);
	assert.equal(host._pdfViewBuffer, null);
	assert.equal(host._pdfViewData, null);
	assert.equal(host._pdfView().buffer, host.exports.memory.buffer);
});

test("pdfhost lookup bounds failure is a trap, not a missing export", () => {
	const host = newHost();
	assert.throws(
		() => host.importLookup(host._goLength - 1, 4),
		/Go memory access out of bounds/,
	);
	assert.equal(host.poisoned, true);
	assert.equal(host.importLookup(0, 1), -1);
});

test("a null bitmap is a trap only when its size could have been allocated", () => {
	const I32 = 0x7f;
	const create = (width, height) => {
		const host = createPdfHost({}, memoryModule);
		const go = new WebAssembly.Memory({ initial: 1 });
		host.attachGo({ mem: go });
		host.functions.push({
			name: "FPDFBitmap_Create",
			fn: () => 0,
			params: [I32, I32, I32],
			results: [I32],
			zeroCheck: 4,
		});
		const stack = new DataView(go.buffer);
		stack.setInt32(0, width, true);
		stack.setInt32(8, height, true);
		return { status: host.importCall(0, 0), poisoned: host.poisoned, result: stack.getUint32(0, true) };
	};
	assert.deepEqual(create(1200, 900), { status: 1, poisoned: true, result: 1200 });
	// A 200 inch square page at 144 DPI: too large to draw, not out of memory.
	assert.deepEqual(create(28800, 28800), { status: 0, poisoned: false, result: 0 });
	assert.deepEqual(create(0, 900), { status: 0, poisoned: false, result: 0 });
});
