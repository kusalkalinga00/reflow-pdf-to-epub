// Built site checks: the hashed module names in engine.js match the files on
// disk and their sha256 prefixes, and _headers caches each for a year.
import test from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { findSiteModule, missingSiteFiles } from "./site-files.mjs";

const siteURL = new URL("../../../dist/site/", import.meta.url);
const requireSite = process.env.REFLOW_REQUIRE_SITE === "1";
const missing = await missingSiteFiles(siteURL);
const skip = missing.length > 0 && !requireSite;

test(
	"built site publishes hashed modules with matching hashes and immutable caching",
	{ skip: skip ? `dist/site is missing ${missing.join(", ")} (run make site)` : false },
	async () => {
		if (missing.length > 0) {
			assert.fail(`REFLOW_REQUIRE_SITE=1 but dist/site is missing ${missing.join(", ")} (run make site)`);
		}

		const engine = await readFile(new URL("engine.js", siteURL), "utf8");
		const headers = await readFile(new URL("_headers", siteURL), "utf8");
		for (const name of ["app", "pdfium"]) {
			const match = new RegExp(`\\b${name}:\\s*"([^"]+)"`).exec(engine);
			assert.ok(match, `dist/site/engine.js has no ${name} module name`);
			const fileName = match[1];
			const found = await findSiteModule(siteURL, name);
			assert.equal(
				found && found.pathname,
				new URL(fileName, siteURL).pathname,
				`expected exactly one hashed ${name} module matching engine.js`,
			);
			const bytes = await readFile(new URL(fileName, siteURL));
			const hash = createHash("sha256").update(bytes).digest("hex").slice(0, 12);
			assert.equal(fileName, `${name}.${hash}.wasm`, `${fileName} hash does not match its sha256`);
			const rule = `/${fileName}\n  Cache-Control: public, max-age=31536000, immutable\n`;
			assert.ok(headers.includes(rule), `_headers lacks the immutable rule for /${fileName}`);
		}
	},
);
