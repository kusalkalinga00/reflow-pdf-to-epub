// Parity test: every browser conversion of the synthetic corpus, a password
// PDF and an image-only scan must produce the same EPUB as the native build.
// The browser side runs the real dist/site/worker.js and pdfhost.js in a Node
// worker thread whose fetch throws, so the worker cannot download anything.
import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, stat } from "node:fs/promises";
import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { fileURLToPath } from "node:url";
import os from "node:os";
import path from "node:path";
import { runConversion } from "./worker-client.mjs";
import { compareEPUB } from "./epub.mjs";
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

test("browser EPUB matches native", { skip: skip ? `dist/site is missing ${missing.join(", ")} (run make site)` : false }, async (t) => {
	if (missing.length > 0) {
		assert.fail(`REFLOW_REQUIRE_SITE=1 but dist/site is missing ${missing.join(", ")} (run make site)`);
	}

	const fixturesDir = await mkdtemp(path.join(os.tmpdir(), "reflow-parity-"));
	t.after(() => rm(fixturesDir, { recursive: true, force: true }));

	try {
		await execFileAsync("go", ["run", "./browser/testgen", "-out", fixturesDir], {
			cwd: repoRoot,
			env: withPDFiumTags(process.env),
			maxBuffer: 16 * 1024 * 1024,
		});
	} catch (err) {
		throw new Error(`testgen failed: ${err.stderr || err.message}`);
	}

	const manifest = JSON.parse(await readFile(path.join(fixturesDir, "manifest.json"), "utf8"));
	const appModule = await WebAssembly.compile(await readFile(new URL("app.wasm", siteURL)));
	const pdfiumModule = await WebAssembly.compile(await readFile(new URL("pdfium.wasm", siteURL)));
	const modules = { app: appModule, pdfium: pdfiumModule };

	for (const fixture of manifest) {
		await t.test(fixture.name, async () => {
			const pdfBytes = await readFile(path.join(fixturesDir, fixture.pdf));
			const { messages, terminal } = await runConversion({
				workerURL,
				modules,
				name: fixture.name + ".pdf",
				password: fixture.password || "",
				pdfBytes,
			});

			assert.equal(messages[0]?.type, "ready", `first message must be ready for ${fixture.name}`);
			const terminals = messages.filter((m) => m?.type === "done" || m?.type === "error");
			assert.equal(terminals.length, 1, `exactly one terminal message for ${fixture.name}`);
			assert.equal(terminal, terminals[0]);

			const progress = messages.filter((m) => m?.type === "progress");
			for (const m of progress) {
				assert.equal(typeof m.stage, "string");
				assert.equal(typeof m.done, "number");
				assert.equal(typeof m.total, "number");
			}
			// Every stage that reported pages must deliver its last page, even if
			// the throttle dropped intermediate page counts.
			const stages = new Map();
			for (const m of progress) {
				if (!stages.has(m.stage)) stages.set(m.stage, []);
				stages.get(m.stage).push(m);
			}
			for (const [stage, events] of stages) {
				const totals = new Set(events.map((m) => m.total).filter((total) => total > 0));
				for (const total of totals) {
					assert.ok(
						events.some((m) => m.total === total && m.done === total),
						`${fixture.name}: stage ${stage} never reported its last page ${total}/${total}`,
					);
				}
			}

			if (fixture.code) {
				assert.equal(terminal.type, "error", `${fixture.name}: expected browser error`);
				assert.equal(terminal.code, fixture.code);
				assert.equal(typeof terminal.message, "string");
				assert.ok(terminal.message.length > 0);
				assert.ok(!messages.some((m) => m.type === "done"), "an error conversion must not send a book");
				return;
			}

			assert.equal(terminal.type, "done", `${fixture.name}: ${terminal.code || ""} ${terminal.message || ""}`);
			assert.equal(typeof terminal.pages, "number");
			assert.equal(typeof terminal.chapters, "number");
			assert.equal(typeof terminal.quality, "object");
			assert.equal(typeof terminal.quality.score, "number");
			assert.equal(typeof terminal.quality.tier, "string");

			const nativeEPUB = await readFile(path.join(fixturesDir, fixture.epub));
			const browserEPUB = Buffer.from(new Uint8Array(terminal.epub));
			const compared = compareEPUB(nativeEPUB, browserEPUB);
			assert.ok(compared > 0, "compared at least one member");
		});
	}
});
