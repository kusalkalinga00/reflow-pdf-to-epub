// Minimal ZIP reader and EPUB comparison for the browser/native parity test.
// It compares every member: XHTML, nav, NCX, CSS and other text members byte
// for byte, the OPF apart from dcterms:modified, and images by format and
// pixel dimensions.
import { inflateRawSync } from "node:zlib";

const EOCD_SIGNATURE = 0x06054b50;
const CENTRAL_SIGNATURE = 0x02014b50;
const LOCAL_SIGNATURE = 0x04034b50;

export function readArchive(bytes) {
	const buf = Buffer.isBuffer(bytes) ? bytes : Buffer.from(bytes.buffer, bytes.byteOffset, bytes.byteLength);
	let eocd = -1;
	const earliest = Math.max(0, buf.length - 22 - 0xffff);
	for (let i = buf.length - 22; i >= earliest; i--) {
		if (buf.readUInt32LE(i) === EOCD_SIGNATURE) {
			eocd = i;
			break;
		}
	}
	if (eocd < 0) throw new Error("not a zip archive: end of central directory not found");

	const count = buf.readUInt16LE(eocd + 10);
	const centralOffset = buf.readUInt32LE(eocd + 16);
	const members = [];
	let pos = centralOffset;
	for (let i = 0; i < count; i++) {
		if (buf.readUInt32LE(pos) !== CENTRAL_SIGNATURE) {
			throw new Error(`invalid central directory entry ${i} at ${pos}`);
		}
		const method = buf.readUInt16LE(pos + 10);
		const compressedSize = buf.readUInt32LE(pos + 20);
		const uncompressedSize = buf.readUInt32LE(pos + 24);
		const nameLength = buf.readUInt16LE(pos + 28);
		const extraLength = buf.readUInt16LE(pos + 30);
		const commentLength = buf.readUInt16LE(pos + 32);
		const localOffset = buf.readUInt32LE(pos + 42);
		const name = buf.toString("utf8", pos + 46, pos + 46 + nameLength);
		pos += 46 + nameLength + extraLength + commentLength;

		if (buf.readUInt32LE(localOffset) !== LOCAL_SIGNATURE) {
			throw new Error(`invalid local header for ${name}`);
		}
		const localNameLength = buf.readUInt16LE(localOffset + 26);
		const localExtraLength = buf.readUInt16LE(localOffset + 28);
		const dataStart = localOffset + 30 + localNameLength + localExtraLength;
		const compressed = buf.subarray(dataStart, dataStart + compressedSize);
		let data;
		if (method === 0) {
			data = Buffer.from(compressed);
		} else if (method === 8) {
			data = inflateRawSync(compressed);
		} else {
			throw new Error(`unsupported zip method ${method} for ${name}`);
		}
		if (data.length !== uncompressedSize) {
			throw new Error(`size mismatch for ${name}: got ${data.length}, central directory says ${uncompressedSize}`);
		}
		members.push({ name, data, method });
	}
	return members;
}

function normalizeOPF(data) {
	return data.toString("utf8").replace(
		/(<meta\b[^>]*\bproperty\s*=\s*["']dcterms:modified["'][^>]*>)[\s\S]*?(<\/meta\s*>)/g,
		"$1<MODIFIED>$2",
	);
}

function imageInfo(data) {
	if (data.length >= 24 &&
		data[0] === 0x89 && data[1] === 0x50 && data[2] === 0x4e && data[3] === 0x47 &&
		data[4] === 0x0d && data[5] === 0x0a && data[6] === 0x1a && data[7] === 0x0a) {
		return { format: "png", width: data.readUInt32BE(16), height: data.readUInt32BE(20) };
	}
	if (data.length >= 4 && data[0] === 0xff && data[1] === 0xd8) {
		let p = 2;
		while (p + 4 <= data.length) {
			while (p < data.length && data[p] === 0xff) p++;
			if (p >= data.length) break;
			const marker = data[p++];
			if (marker === 0xd8 || marker === 0x01 || (marker >= 0xd0 && marker <= 0xd7)) continue;
			if (marker === 0xd9) break;
			if (p + 2 > data.length) break;
			const length = data.readUInt16BE(p);
			if (length < 2 || p + length > data.length) break;
			const isSOF = marker >= 0xc0 && marker <= 0xcf &&
				marker !== 0xc4 && marker !== 0xc8 && marker !== 0xcc;
			if (isSOF) {
				if (length < 7) break;
				return {
					format: "jpeg",
					width: data.readUInt16BE(p + 5),
					height: data.readUInt16BE(p + 3),
				};
			}
			p += length;
		}
	}
	if (data.length >= 10 &&
		data[0] === 0x47 && data[1] === 0x49 && data[2] === 0x46) {
		return { format: "gif", width: data.readUInt16LE(6), height: data.readUInt16LE(8) };
	}
	if (data.length >= 30 &&
		data.toString("ascii", 0, 4) === "RIFF" &&
		data.toString("ascii", 8, 12) === "WEBP") {
		const kind = data.toString("ascii", 12, 16);
		if (kind === "VP8X" && data.length >= 30) {
			return {
				format: "webp",
				width: 1 + data.readUIntLE(24, 3),
				height: 1 + data.readUIntLE(27, 3),
			};
		}
		if (kind === "VP8 " && data.length >= 30) {
			return { format: "webp", width: data.readUInt16LE(26) & 0x3fff, height: data.readUInt16LE(28) & 0x3fff };
		}
		if (kind === "VP8L" && data.length >= 25) {
			const bits = data.readUInt32LE(21);
			return { format: "webp", width: 1 + (bits & 0x3fff), height: 1 + ((bits >> 14) & 0x3fff) };
		}
	}
	return null;
}

function firstDiff(a, b) {
	const n = Math.min(a.length, b.length);
	for (let i = 0; i < n; i++) {
		if (a[i] !== b[i]) return i;
	}
	return n;
}

function snippet(buf, at) {
	const start = Math.max(0, at - 24);
	const end = Math.min(buf.length, at + 40);
	return JSON.stringify(buf.subarray(start, end).toString("utf8"));
}

function isTextMember(name) {
	return name.endsWith(".xhtml") || name.endsWith(".ncx") || name.endsWith(".css") ||
		name.endsWith(".html") || name.endsWith(".htm") || name.endsWith(".nav");
}

// compareEPUB compares two EPUB archives and throws a descriptive Error on the
// first real difference. It returns the number of members compared.
export function compareEPUB(nativeBytes, browserBytes) {
	const native = readArchive(nativeBytes);
	const browser = readArchive(browserBytes);

	const nativeNames = native.map((m) => m.name);
	const browserNames = browser.map((m) => m.name);
	if (nativeNames.length !== browserNames.length ||
		nativeNames.some((name, i) => name !== browserNames[i])) {
		throw new Error(`archive member list differs:\n  native:  ${nativeNames.join(", ")}\n  browser: ${browserNames.join(", ")}`);
	}

	const browserByName = new Map(browser.map((m) => [m.name, m]));
	for (const nm of native) {
		const bm = browserByName.get(nm.name);
		if (!bm) throw new Error(`browser archive is missing member ${nm.name}`);

		if (nm.name.endsWith(".opf")) {
			const nText = normalizeOPF(nm.data);
			const bText = normalizeOPF(bm.data);
			if (nText !== bText) {
				throw new Error(`OPF ${nm.name} differs apart from dcterms:modified:\n  native:  ${JSON.stringify(nText.slice(0, 300))}\n  browser: ${JSON.stringify(bText.slice(0, 300))}`);
			}
			continue;
		}

		const nImage = imageInfo(nm.data);
		const bImage = imageInfo(bm.data);
		if (nImage || bImage) {
			if (!nImage || !bImage) {
				throw new Error(`member ${nm.name}: native is ${nImage ? nImage.format : "not an image"}, browser is ${bImage ? bImage.format : "not an image"}`);
			}
			if (nImage.format !== bImage.format || nImage.width !== bImage.width || nImage.height !== bImage.height) {
				throw new Error(`image ${nm.name} differs: native ${nImage.format} ${nImage.width}x${nImage.height}, browser ${bImage.format} ${bImage.width}x${bImage.height}`);
			}
			continue;
		}

		if (!nm.data.equals(bm.data)) {
			const at = firstDiff(nm.data, bm.data);
			const kind = isTextMember(nm.name) ? "text" : "member";
			throw new Error(`${kind} ${nm.name} differs at byte ${at} (native ${nm.data.length} bytes, browser ${bm.data.length} bytes):\n  native:  ${snippet(nm.data, at)}\n  browser: ${snippet(bm.data, at)}`);
		}
	}
	return native.length;
}
