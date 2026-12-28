// worker.js runs one conversion in a module web worker. The page sends the
// compiled app and pdfium modules, the PDF bytes and the password once; this
// worker answers with progress events and exactly one terminal message.

import "./wasm_exec.js";
import pdfiumSignatures from "./pdfium-signatures.js";
import { createPdfHost } from "./pdfhost.js";

const STOPPED = "The converter stopped unexpectedly.";
const PROGRESS_INTERVAL_MS = 100;

let started = false;
let terminalSent = false;

function sendTerminalError(code, message) {
	if (terminalSent) return;
	terminalSent = true;
	self.postMessage({ type: "error", code, message });
}

self.addEventListener("error", (event) => {
	event?.preventDefault?.();
	sendTerminalError("internal", STOPPED);
});

self.addEventListener("unhandledrejection", (event) => {
	event?.preventDefault?.();
	sendTerminalError("internal", STOPPED);
});

self.addEventListener("message", (event) => {
	if (started) return;
	started = true;
	Promise.resolve()
		.then(() => convert(event?.data))
		.catch(() => sendTerminalError("internal", STOPPED));
});

// The page can tell a downloaded worker script from a crashed one because this
// arrives before any conversion work. It is not a terminal message.
self.postMessage({ type: "ready" });

async function convert(msg) {
	const name = typeof msg?.name === "string" ? msg.name : "";
	const password = typeof msg?.password === "string" ? msg.password : "";
	const pdf = msg?.pdf;
	const modules = msg?.modules;
	if (!(pdf instanceof ArrayBuffer) ||
		!(modules?.app instanceof WebAssembly.Module) ||
		!(modules?.pdfium instanceof WebAssembly.Module)) {
		sendTerminalError("internal", STOPPED);
		return;
	}

	// Export signatures were generated from the pinned pdfium.wasm at build
	// time, so the worker downloads nothing the page already compiled.
	const host = createPdfHost(pdfiumSignatures, modules.pdfium);

	const input = new Uint8Array(pdf);
	let lastStage = "";
	let lastTotal = -1;
	let lastTime = -Infinity;

	globalThis.__reflow = {
		request: { name, password, pdf: input },
		progress(stage, done, total) {
			const s = String(stage);
			const d = Number(done) || 0;
			const t = Number(total) || 0;
			const now = performance.now();
			const stageChanged = s !== lastStage;
			const totalChanged = t !== lastTotal;
			const lastPage = t > 0 && d === t;
			if (!stageChanged && !totalChanged && !lastPage && now - lastTime < PROGRESS_INTERVAL_MS) return;
			lastStage = s;
			lastTotal = t;
			lastTime = now;
			self.postMessage({ type: "progress", stage: s, done: d, total: t });
		},
		done(bytes, pages, chapters, qualityJSON) {
			if (terminalSent) return;
			const u8 = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
			let buffer;
			if (u8.byteOffset === 0 && u8.byteLength === u8.buffer.byteLength) {
				buffer = u8.buffer;
			} else {
				buffer = u8.slice().buffer;
			}
			const quality = JSON.parse(String(qualityJSON));
			terminalSent = true;
			self.postMessage({
				type: "done",
				epub: buffer,
				pages: Number(pages) || 0,
				chapters: Number(chapters) || 0,
				quality,
			}, [buffer]);
		},
		error(code, message) {
			sendTerminalError(String(code || "internal"), String(message || STOPPED));
		},
	};

	const go = new Go();
	go.argv = ["reflow"];
	go.env = {};
	// wasm_exec only warns on a non-zero exit; every exit that did not already
	// send a terminal message is an early exit and must fail closed.
	go.exit = () => {
		if (!terminalSent) sendTerminalError("internal", STOPPED);
	};
	go.importObject.pdfhost = host.imports.pdfhost;

	const app = new WebAssembly.Instance(modules.app, go.importObject);
	host.attachGo(app.exports);

	let running;
	try {
		running = go.run(app);
	} catch {
		sendTerminalError("internal", STOPPED);
		return;
	}
	running
		.then(() => {
			if (!terminalSent) sendTerminalError("internal", STOPPED);
		})
		.catch(() => sendTerminalError("internal", STOPPED));
}
