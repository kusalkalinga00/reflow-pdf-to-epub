// Worker contract tests: ready before any work, bad-password messages, a trap
// in the middle of a conversion (exactly one internal error, no book), and an
// early Go exit. The worker runs the real dist/site/worker.js and pdfhost.js;
// worker-harness.mjs makes globalThis.fetch throw, so any worker fetch fails.
import test from "node:test";
import assert from "node:assert/strict";
import { cp, mkdtemp, readFile, rm, stat, writeFile } from "node:fs/promises";
import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { fileURLToPath, pathToFileURL } from "node:url";
import os from "node:os";
import path from "node:path";
import { runConversion } from "./worker-client.mjs";
import { withPDFiumTags } from "./go-env.mjs";

const execFileAsync = promisify(execFile);
const repoRoot = fileURLToPath(new URL("../../../", import.meta.url));
const siteURL = new URL("../../../dist/site/", import.meta.url);
const workerURL = new URL("worker.js", siteURL);
const requireSite = process.env.REFLOW_REQUIRE_SITE === "1";
const required = [
	"worker.js",
	"pdfhost.js",
	"wasm_exec.js",
	"app.wasm",
	"pdfium.wasm",
	"pdfium-signatures.js",
];
const STOPPED = "The converter stopped unexpectedly.";

async function missingSiteFiles() {
	const missing = [];
	for (const name of required) {
		try {
			await stat(new URL(name, siteURL));
		} catch {
			missing.push(name);
		}
	}
	return missing;
}

const missing = await missingSiteFiles();
const skip = missing.length > 0 && !requireSite;

// uleb builds an unsigned LEB128 value.
function uleb(value) {
	const out = [];
	let v = value >>> 0;
	do {
		let b = v & 0x7f;
		v >>>= 7;
		if (v) b |= 0x80;
		out.push(b);
	} while (v);
	return out;
}

// fakeEarlyExitApp builds a minimal WebAssembly module that satisfies
// wasm_exec's go.run(instance) and immediately calls runtime.wasmExit(0), so
// worker.js must turn an early Go exit into one internal error.
function fakeEarlyExitApp() {
	const str = (s) => [...uleb(s.length), ...Buffer.from(s)];
	const section = (id, content) => [id, ...uleb(content.length), ...content];
	const type0 = [0x60, ...uleb(2), 0x7f, 0x7f, ...uleb(0)]; // run(argc, argv)
	const type1 = [0x60, ...uleb(1), 0x7f, ...uleb(0)]; // runtime.wasmExit(sp)
	const bytes = new Uint8Array([
		0, 0x61, 0x73, 0x6d, 1, 0, 0, 0,
		...section(1, [...uleb(2), ...type0, ...type1]),
		...section(2, [...uleb(1), ...str("gojs"), ...str("runtime.wasmExit"), 0, ...uleb(1)]),
		...section(3, [...uleb(1), ...uleb(0)]),
		...section(5, [...uleb(1), 0, ...uleb(1)]),
		...section(7, [
			...uleb(2),
			...str("mem"), 2, ...uleb(0),
			...str("run"), 0, ...uleb(1),
		]),
		// locals: none; i32.const 0; call 0; end
		...section(10, [...uleb(1), ...uleb(6), 0, 0x41, 0, 0x10, 0, 0x0b]),
	]);
	return new WebAssembly.Module(bytes);
}

test("browser worker contract", { skip: skip ? `dist/site is missing ${missing.join(", ")} (run make site)` : false }, async (t) => {
	if (missing.length > 0) {
		assert.fail(`REFLOW_REQUIRE_SITE=1 but dist/site is missing ${missing.join(", ")} (run make site)`);
	}

	const fixturesDir = await mkdtemp(path.join(os.tmpdir(), "reflow-worker-"));
	const trapSiteDir = await mkdtemp(path.join(os.tmpdir(), "reflow-trap-site-"));
	t.after(() => rm(fixturesDir, { recursive: true, force: true }));
	t.after(() => rm(trapSiteDir, { recursive: true, force: true }));

	try {
		await execFileAsync("go", ["run", "./browser/testgen", "-out", fixturesDir], {
			cwd: repoRoot,
			env: withPDFiumTags(process.env),
			maxBuffer: 16 * 1024 * 1024,
		});
	} catch (err) {
		throw new Error(`testgen failed: ${err.stderr || err.message}`);
	}

	const appModule = await WebAssembly.compile(await readFile(new URL("app.wasm", siteURL)));
	const pdfiumModule = await WebAssembly.compile(await readFile(new URL("pdfium.wasm", siteURL)));
	const modules = { app: appModule, pdfium: pdfiumModule };
	const singlePDF = await readFile(path.join(fixturesDir, "single-column.pdf"));
	const lockedPDF = await readFile(path.join(fixturesDir, "locked.pdf"));

	function assertReady(messages, label) {
		const ready = messages.filter((m) => m?.type === "ready");
		assert.equal(ready.length, 1, `${label}: ready must be posted exactly once`);
		assert.equal(messages[0]?.type, "ready", `${label}: ready must be the first message`);
	}

	function assertOneTerminal(messages, terminal, type) {
		const terminals = messages.filter((m) => m?.type === "done" || m?.type === "error");
		assert.equal(terminals.length, 1, "exactly one terminal message");
		assert.equal(terminals[0], terminal);
		assert.equal(terminal.type, type);
	}

	await t.test("ready precedes progress and done", async () => {
		const { messages, terminal } = await runConversion({
			workerURL,
			modules,
			name: "single-column.pdf",
			pdfBytes: singlePDF,
		});
		assertReady(messages, "single-column");
		assertOneTerminal(messages, terminal, "done");
		assert.ok(messages.some((m) => m.type === "progress"), "progress was reported");
		assert.ok(
			messages.some((m) => m.type === "progress" && m.stage === "reading" && m.total > 0 && m.done === m.total),
			"reading progress reached its last page",
		);
		assert.ok(
			messages.some((m) => m.type === "progress" && m.stage === "validating"),
			"the finished book was checked",
		);
		assert.ok(terminal.epub instanceof ArrayBuffer || terminal.epub instanceof Uint8Array, "a book was returned");
	});

	await t.test("bad password messages", async () => {
		const absent = await runConversion({
			workerURL,
			modules,
			name: "locked.pdf",
			pdfBytes: lockedPDF,
		});
		assertReady(absent.messages, "locked/no password");
		assertOneTerminal(absent.messages, absent.terminal, "error");
		assert.equal(absent.terminal.code, "password");
		assert.equal(absent.terminal.message, "This PDF is password-protected. Enter its password to continue.");
		assert.ok(!absent.messages.some((m) => m.type === "done"));

		const wrong = await runConversion({
			workerURL,
			modules,
			name: "locked.pdf",
			password: "wrong-password",
			pdfBytes: lockedPDF,
		});
		assertReady(wrong.messages, "locked/wrong password");
		assertOneTerminal(wrong.messages, wrong.terminal, "error");
		assert.equal(wrong.terminal.code, "password");
		assert.equal(wrong.terminal.message, "That password did not open the PDF.");
		assert.ok(!wrong.messages.some((m) => m.type === "done"));
	});

	await t.test("a trap mid-conversion gives one internal error and no book", async () => {
		for (const name of ["worker.js", "pdfhost.js", "wasm_exec.js"]) {
			await cp(new URL(name, siteURL), path.join(trapSiteDir, name));
		}
		const signatures = JSON.parse(JSON.stringify((await import(new URL("pdfium-signatures.js", siteURL))).default));
		assert.ok(signatures.FPDFLink_Enumerate, "generated signatures include FPDFLink_Enumerate");
		// Make the host read an i64 argument and pass it to a function expecting
		// i32 slices, which traps when FPDFLink_Enumerate runs during the first
		// page's extraction. That call sits inside a loop that skips errors, so
		// this also checks the trap cannot hide behind it.
		signatures.FPDFLink_Enumerate = { params: [0x7e], results: [0x7f] };
		await writeFile(
			path.join(trapSiteDir, "pdfium-signatures.js"),
			`export default ${JSON.stringify(signatures)};\n`,
		);

		const { messages, terminal } = await runConversion({
			workerURL: new URL("worker.js", pathToFileURL(trapSiteDir + path.sep)),
			modules,
			name: "single-column.pdf",
			pdfBytes: singlePDF,
		});
		assertReady(messages, "trap");
		assertOneTerminal(messages, terminal, "error");
		assert.equal(terminal.code, "internal");
		assert.equal(terminal.message, STOPPED);
		assert.ok(messages.some((m) => m.type === "progress"), "the trap happened after conversion started");
		assert.ok(!messages.some((m) => m.type === "done"), "no partial book was sent");
	});

	await t.test("malloc returning null mid-conversion gives one internal error and no book", async () => {
		const { messages, terminal } = await runConversion({
			workerURL,
			modules,
			name: "single-column.pdf",
			pdfBytes: singlePDF,
			tamper: {
				// Fail a non-zero allocation after the conversion has started;
				// the allocation calls live in sections extraction skips on error.
				malloc: { onCall: 20, nonZeroArg: 0 },
			},
		});
		assertReady(messages, "malloc failure");
		assertOneTerminal(messages, terminal, "error");
		assert.equal(terminal.code, "internal");
		assert.equal(terminal.message, STOPPED);
		assert.ok(messages.some((m) => m.type === "progress"), "malloc failed during conversion");
		assert.ok(!messages.some((m) => m.type === "done"), "no partial book was sent");
	});

	await t.test("bitmap creation returning null gives one internal error and no book", async () => {
		const vectorPDF = await readFile(path.join(fixturesDir, "vector-figure.pdf"));
		const { messages, terminal } = await runConversion({
			workerURL,
			modules,
			name: "vector-figure.pdf",
			pdfBytes: vectorPDF,
			tamper: {
				FPDFBitmap_Create: { onCall: 1 },
				FPDFBitmap_CreateEx: { onCall: 1 },
			},
		});
		assertReady(messages, "bitmap failure");
		assertOneTerminal(messages, terminal, "error");
		assert.equal(terminal.code, "internal");
		assert.equal(terminal.message, STOPPED);
		assert.ok(messages.some((m) => m.type === "progress"), "bitmap creation failed during conversion");
		assert.ok(!messages.some((m) => m.type === "done"), "no partial book was sent");
	});

	await t.test("a trap in the deferred document close gives one internal error and no book", async () => {
		const { messages, terminal } = await runConversion({
			workerURL,
			modules,
			name: "single-column.pdf",
			pdfBytes: singlePDF,
			tamper: {
				// The close runs in a deferred call after extraction's last
				// health check; main must still see the poison before sending done.
				FPDF_CloseDocument: { onCall: 1, trap: true },
			},
		});
		assertReady(messages, "deferred close trap");
		assertOneTerminal(messages, terminal, "error");
		assert.equal(terminal.code, "internal");
		assert.equal(terminal.message, STOPPED);
		assert.ok(messages.some((m) => m.type === "progress"), "the close trap happened after conversion started");
		assert.ok(!messages.some((m) => m.type === "done"), "no book was sent after the close trap");
	});

	await t.test("an early Go exit gives one internal error", async () => {
		const { messages, terminal } = await runConversion({
			workerURL,
			modules: { app: fakeEarlyExitApp(), pdfium: pdfiumModule },
			name: "single-column.pdf",
			pdfBytes: singlePDF,
		});
		assertReady(messages, "early exit");
		assertOneTerminal(messages, terminal, "error");
		assert.equal(terminal.code, "internal");
		assert.equal(terminal.message, STOPPED);
		assert.ok(!messages.some((m) => m.type === "done"));
	});
});
