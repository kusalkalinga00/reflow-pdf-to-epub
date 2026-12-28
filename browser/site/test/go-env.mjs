// The native fixture generator builds internal/extract through cgo; PDFium's
// experimental bindings are only compiled when the pdfium_experimental tag is
// present. Inherit GOFLAGS, adding the tag when the caller did not set it.
export function withPDFiumTags(env = process.env) {
	const next = { ...env };
	const flags = next.GOFLAGS || "";
	const tagPattern = /(^|\s)-tags(?:=|\s+)(\S+)/;
	const match = tagPattern.exec(flags);
	if (!match) {
		next.GOFLAGS = flags ? `${flags} -tags=pdfium_experimental` : "-tags=pdfium_experimental";
		return next;
	}
	const tags = match[2].split(/[,\s]+/).filter(Boolean);
	if (!tags.includes("pdfium_experimental")) {
		next.GOFLAGS = flags.replace(tagPattern, `${match[1]}-tags=${[...tags, "pdfium_experimental"].join(",")}`);
	}
	return next;
}
