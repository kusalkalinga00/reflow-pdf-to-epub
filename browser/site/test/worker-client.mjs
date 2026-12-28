// Spawns a Node worker thread running the real dist/site/worker.js through
// worker-harness.mjs and collects its messages until the terminal one.
import { Worker } from "node:worker_threads";

const harnessURL = new URL("./worker-harness.mjs", import.meta.url);

export function runConversion({ siteRoot, workerURL, modules, name, password = "", pdfBytes, onMessage }) {
	return new Promise((resolve, reject) => {
		const messages = [];
		const worker = new Worker(harnessURL, {
			workerData: {
				siteRoot: siteRoot.href,
				workerURL: workerURL.href,
			},
		});

		let settled = false;
		const finish = (fn, value) => {
			if (settled) return;
			settled = true;
			Promise.resolve(worker.terminate()).then(
				() => fn(value),
				() => fn(value),
			);
		};

		worker.on("message", (message) => {
			messages.push(message);
			onMessage?.(message);
			if (message?.type === "done" || message?.type === "error") {
				finish(resolve, { messages, terminal: message });
			}
		});
		worker.on("error", (err) => finish(reject, err));
		worker.on("exit", (code) => {
			if (!settled) finish(reject, new Error(`worker exited with code ${code} before a terminal message`));
		});

		const pdf = Uint8Array.from(pdfBytes).buffer;
		worker.postMessage({
			type: "convert",
			name,
			password,
			pdf,
			modules,
		}, [pdf]);
	});
}
