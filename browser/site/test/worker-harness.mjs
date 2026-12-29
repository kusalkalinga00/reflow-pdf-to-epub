// Worker entry used by the Node parity test. It presents the browser module
// worker globals to the real dist/site/worker.js and deletes Node's fs, path
// and process globals before wasm_exec.js loads, so Go sees the same fileless
// stubs a browser worker would give it.
import { parentPort, workerData } from "node:worker_threads";

const nodeProcess = globalThis.process;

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

const tamper = workerData.tamper;
if (tamper) {
	const OriginalInstance = WebAssembly.Instance;
	class TamperedInstance extends OriginalInstance {
		constructor(module, imports) {
			super(module, imports);
			const real = this.exports;
			const wrapped = {};
			for (const key of Object.keys(real)) wrapped[key] = real[key];
			for (const [name, spec] of Object.entries(tamper)) {
				const realFn = real[name];
				if (typeof realFn !== "function") continue;
				let calls = 0;
				wrapped[name] = (...args) => {
					if (spec.nonZeroArg !== undefined && args[spec.nonZeroArg] === 0) {
						return realFn(...args);
					}
					calls++;
					if (spec.onCall && calls === spec.onCall) {
						if (spec.trap) throw new Error(`injected trap in ${name}`);
						return 0;
					}
					return realFn(...args);
				};
			}
			Object.defineProperty(this, "exports", { value: wrapped, configurable: true });
		}
	}
	globalThis.WebAssembly.Instance = TamperedInstance;
}

globalThis.self = globalThis;
globalThis.addEventListener = addEventListener;
globalThis.removeEventListener = removeEventListener;
globalThis.postMessage = (message, transfer) => parentPort.postMessage(message, transfer);

// The worker must not fetch anything: the page already compiled both wasm
// modules and the signatures were generated at build time.
globalThis.fetch = () => {
	throw new Error("worker-harness: worker fetch is not allowed");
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
