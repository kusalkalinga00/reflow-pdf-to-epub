// Locate the built site's content-hashed WebAssembly modules. Zero or more
// than one match counts as missing.
import { readdir, stat } from "node:fs/promises";

const MODULE_NAMES = ["app", "pdfium"];
const REQUIRED_FILES = [
	"worker.js",
	"pdfhost.js",
	"wasm_exec.js",
	"pdfium-signatures.js",
	"engine.js",
	"_headers",
];

export async function findSiteModule(siteURL, name) {
	let entries;
	try {
		entries = await readdir(siteURL);
	} catch {
		return null;
	}
	const pattern = new RegExp(`^${name}\\.[0-9a-f]{12}\\.wasm$`);
	const matches = entries.filter((entry) => pattern.test(entry));
	if (matches.length !== 1) return null;
	return new URL(matches[0], siteURL);
}

export async function missingSiteFiles(siteURL) {
	const missing = [];
	for (const name of REQUIRED_FILES) {
		try {
			await stat(new URL(name, siteURL));
		} catch {
			missing.push(name);
		}
	}
	for (const name of MODULE_NAMES) {
		if (!(await findSiteModule(siteURL, name))) missing.push(`${name}.<hash>.wasm`);
	}
	return missing;
}
