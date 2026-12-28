// Worker entry used by the Node parity test. It presents the browser module
// worker globals to the real dist/site/worker.js and deletes Node's fs, path
// and process globals before wasm_exec.js loads, so Go sees the same fileless
// stubs a browser worker would give it.
import { parentPort, workerData } from "node:worker_threads";
import { readFile } from "node:fs/promises";

const nodeProcess = globalThis.process;
const siteRoot = new URL(workerData.siteRoot);
const sitePrefix = decodeURIComponent(siteRoot.pathname);

delete globalThis.process;
delete globalThis.fs;
delete globalThis.path;
delete globalThis.require;
delete globalThis.module;
delete globalThis.__filename;
delete globalThis.__dirname;

const listeners = new Map();
const pendingMessages = [];

function addEventListener(type, fn) {
	let list = listeners.get(type);
	if (!list) {
		list = [];
		listeners.set(type, list);
	}
	list.push(fn);
	if (type === "message") flushMessages();
}

function removeEventListener(type, fn) {
	const list = listeners.get(type);
	if (!list) return;
	const i = list.indexOf(fn);
	if (i >= 0) list.splice(i, 1);
}

function dispatch(type, event) {
	const list = listeners.get(type);
	if (!list) return;
	for (const fn of [...list]) fn(event);
}

function flushMessages() {
	while (pendingMessages.length > 0) {
		const handlerList = listeners.get("message");
		if (!handlerList || handlerList.length === 0) return;
		dispatch("message", { data: pendingMessages.shift() });
	}
}

globalThis.self = globalThis;
globalThis.addEventListener = addEventListener;
globalThis.removeEventListener = removeEventListener;
globalThis.postMessage = (message, transfer) => parentPort.postMessage(message, transfer);

// The worker reads sibling pdfium.wasm bytes to parse export signatures. Serve
// only files inside dist/site, as a browser's same-origin fetch would.
globalThis.fetch = async (input) => {
	const url = input instanceof URL ? input : new URL(String(input));
	if (url.protocol !== "file:") throw new Error(`worker-harness: unsupported fetch URL ${url}`);
	const pathName = decodeURIComponent(url.pathname);
	if (!pathName.startsWith(sitePrefix)) throw new Error(`worker-harness: fetch outside site root: ${pathName}`);
	const data = await readFile(url);
	return {
		ok: true,
		status: 200,
		async arrayBuffer() {
			return data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength);
		},
	};
};

parentPort.on("message", (data) => {
	const handlerList = listeners.get("message");
	if (!handlerList || handlerList.length === 0) {
		pendingMessages.push(data);
		return;
	}
	for (const fn of [...handlerList]) fn({ data });
});

nodeProcess.on("uncaughtException", (err) => {
	dispatch("error", {
		error: err,
		message: err?.message,
		preventDefault() {},
	});
});

nodeProcess.on("unhandledRejection", (reason) => {
	dispatch("unhandledrejection", {
		reason,
		preventDefault() {},
	});
});

await import(workerData.workerURL);
