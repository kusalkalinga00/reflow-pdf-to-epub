import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import vm from "node:vm";

const repo = new URL("../../../", import.meta.url);
const serverEngineSource = fs.readFileSync(new URL("internal/web/static/engine.js", repo), "utf8");
const browserEngineSource = fs.readFileSync(new URL("browser/site/engine.js", repo), "utf8");
const appSource = fs.readFileSync(new URL("internal/web/static/app.js", repo), "utf8");
const indexSource = fs.readFileSync(new URL("internal/web/static/index.html", repo), "utf8");
const headersSource = fs.readFileSync(new URL("browser/site/_headers", repo), "utf8");

function loadServerEngine() {
  const sandbox = {
    console,
    FormData,
    File,
    Blob,
    Uint8Array,
    ArrayBuffer,
    Promise,
    Map,
    Set,
    Error,
    fetch: async () => {
      throw new Error("unexpected request at load");
    },
    setTimeout,
    clearTimeout,
  };
  sandbox.globalThis = sandbox;
  vm.createContext(sandbox);
  vm.runInContext(serverEngineSource, sandbox, { filename: "engine.js" });
  return sandbox.ReflowEngine;
}

function loadBrowserEngine() {
  class FakeWorker {
    constructor(url, options) {
      const type = options && options.type;
      this.url = String(url);
      this.options = { type };
    }
    postMessage() {}
    terminate() {}
  }
  const sandbox = {
    console,
    document: { baseURI: "https://example.test/site/" },
    URL,
    Blob,
    FormData,
    File,
    Uint8Array,
    ArrayBuffer,
    Promise,
    Map,
    Set,
    Error,
    AbortController,
    setTimeout,
    clearTimeout,
    Worker: FakeWorker,
    WebAssembly: { compile: async () => ({}) },
    fetch: async () => ({
      ok: true,
      async arrayBuffer() {
        return new ArrayBuffer(0);
      },
    }),
  };
  sandbox.globalThis = sandbox;
  vm.createContext(sandbox);
  vm.runInContext(browserEngineSource, sandbox, { filename: "browser-engine.js" });
  return sandbox.ReflowEngine;
}

test("both engines expose the page engine contract", () => {
  const server = loadServerEngine();
  const browser = loadBrowserEngine();

  for (const engine of [server, browser]) {
    assert.equal(typeof engine.copy, "object");
    assert.equal(typeof engine.start, "function");
    assert.equal(typeof engine.copy.uploadHeading, "string");
    assert.equal(typeof engine.copy.uploadStep, "string");
    assert.equal(typeof engine.copy.footer, "string");
  }
  assert.equal(server.supported, true);
  assert.equal(browser.supported, true);
  assert.equal(typeof server.kindle, "function");
  assert.equal(browser.kindle, undefined);
});

test("the server copy keeps today's wording", () => {
  const { copy } = loadServerEngine();

  assert.equal(copy.idleNote, "Or drop it anywhere on this page. Up to 100 MB and 1,000 pages.");
  assert.equal(copy.footer, "Converted in memory. Nothing is saved.");
  assert.equal(copy.uploadHeading, "Uploading…");
  assert.equal(copy.uploadStep, "Upload");
  assert.equal(copy.openingHeading, "Opening the PDF…");
  assert.equal(copy.queuedHeading, "Waiting for a free converter…");
  assert.equal(copy.workingNote, "");
  assert.equal(copy.failedHeadings.network, "Reflow is not responding");
  assert.equal(copy.failedHeadings["not-found"], "This conversion has expired");
  assert.equal(copy.failedHints["too-large"], "Split the PDF into parts, or start Reflow with a higher -max-mb.");
  assert.equal(copy.failedHints["too-many-pages"], "Split the PDF into parts and convert them one at a time.");
  assert.equal(copy.failedHints.invalid, "Choose a file that ends in .pdf and opens in a PDF reader.");
  assert.equal(copy.failedHints["no-text"], "There are no words or images in this file to build a book from.");
  assert.equal(copy.failedHints.busy, "Other books are converting. Wait a moment and try again.");
  assert.equal(copy.failedHints.timeout, "Try a smaller part of the PDF.");
  assert.equal(copy.failedHints.network, "Check that the server is still running, then try again.");
  assert.equal(copy.failedHints["not-found"], "Convert the PDF again.");
  assert.equal(copy.fallbackHint, "Try again. If it keeps failing, the PDF may be damaged.");
  assert.equal(copy.failedFallbackHeading, "Conversion failed");
  assert.equal(copy.kindleNotes.idle, "AZW3 is for copying to a Kindle over USB. For Send to Kindle, use the EPUB.");
  assert.equal(copy.kindleNotes.preparing, "Preparing the Kindle file. Large books take longer.");
  assert.equal(copy.kindleNotes.saved, "Kindle file saved. Copy it to your Kindle over USB.");
  assert.equal(copy.kindleNotes.expired, "This conversion has expired. Convert the PDF again to get the Kindle file.");
  assert.equal(copy.kindleFailedNotes.unreachable, "Reflow is not responding. Check that the server is still running, then try again.");
  assert.equal(copy.kindleFailedNotes.busy, "Other books are converting. Wait a moment and try again.");
  assert.equal(copy.kindleFailedNotes.other, "Couldn’t make the Kindle file. Try again.");
  assert.equal(copy.kindleAnnounce.preparing, "Preparing the Kindle file.");
  assert.equal(copy.kindleAnnounce.saved, "Kindle file saved.");
});

test("the browser copy carries the browser wording and failure map", () => {
  const { copy } = loadBrowserEngine();

  assert.equal(
    copy.idleNote,
    "Or drop it anywhere on this page. Up to 100 MB and 1,000 pages. Very large books can run out of memory."
  );
  assert.equal(copy.footer, "Converted in your browser. Your PDF is never uploaded.");
  assert.equal(copy.uploadHeading, "Opening the file…");
  assert.equal(copy.uploadStep, "Open");
  assert.equal(copy.openingHeading, "Opening the file…");
  assert.equal(copy.waitHeading, "Loading the converter…");
  assert.equal(copy.waitNote, "About 8 MB on your first visit. Your PDF stays on your device.");
  assert.equal(copy.waitAnnounce, "Loading the converter.");
  assert.equal(copy.workingNote, "Keep this tab open. Large books take longer, especially on phones.");

  assert.deepEqual({ ...copy.failed.load }, {
    heading: "The converter didn’t download",
    hint: "Check your connection, then try again. Your PDF was not uploaded.",
    retry: true,
  });
  assert.deepEqual({ ...copy.failed.unsupported }, {
    heading: "This browser can’t run the converter",
    hint: "Update your browser, or open this page in a current version of Chrome, Edge, Firefox or Safari.",
    retry: false,
    hideFile: true,
    hideChoose: true,
    hideActions: true,
  });
  assert.deepEqual({ ...copy.failed.internal }, {
    heading: "The conversion stopped",
    hint: "This device may have run out of memory. Close other tabs and try again, split the PDF, or use a computer.",
    retry: true,
  });
  assert.deepEqual({ ...copy.failed["too-large"] }, {
    heading: "This PDF is larger than the 100 MB limit",
    hint: "Split the PDF into parts and convert them one at a time.",
    retry: false,
  });
  assert.deepEqual({ ...copy.failed["no-text"] }, {
    heading: "Nothing to put in a book",
    hint: "There are no words or images in this file to build a book from.",
    retry: false,
  });
  assert.deepEqual({ ...copy.failed["invalid-output"] }, {
    heading: "The book didn’t pass our checks",
    hint: "No EPUB was saved. Try another PDF.",
    retry: false,
  });
  assert.deepEqual({ ...copy.unknownFailure }, {
    heading: "The conversion stopped",
    hint: "This device may have run out of memory. Close other tabs and try again, split the PDF, or use a computer.",
    retry: true,
  });
  assert.equal(copy.failedHints.invalid, "Choose a file that ends in .pdf and opens in a PDF reader.");
  assert.equal(copy.failedHints["too-many-pages"], "Split the PDF into parts and convert them one at a time.");
  assert.equal(copy.kindleNotes, undefined);
});

test("app.js contains no transport or browser/server wording", () => {
  assert.equal(/\bfetch\b/.test(appSource), false, "app.js mentions fetch");
  assert.equal(/\/api\b/.test(appSource), false, "app.js mentions /api");
  assert.equal(/\bWorker\b/.test(appSource), false, "app.js mentions Worker");
  assert.equal(/\bworker\b/i.test(appSource), false, "app.js mentions worker");
  assert.equal(/\bserver\b/i.test(appSource), false, "app.js mentions server");
  assert.equal(/\bbrowser\b/i.test(appSource), false, "app.js mentions browser");
  assert.equal(/EPUBCheck/i.test(appSource), false, "app.js mentions EPUBCheck");

  for (const old of [
    "Uploading…",
    "Converted in memory. Nothing is saved.",
    "Reflow is not responding",
    "Check that the server is still running",
    "AZW3 is for copying to a Kindle over USB",
    "Preparing the Kindle file",
    "Split the PDF into parts, or start Reflow with a higher -max-mb.",
    "That is not a PDF.",
  ]) {
    assert.equal(appSource.includes(old), false, `app.js still contains ${JSON.stringify(old)}`);
  }

  for (const want of ["globalThis.ReflowEngine", "engine.start", "engine.copy", "engine.kindle", "engine.supported", "copy.failed", "copy.kindleNotes"]) {
    assert.equal(appSource.includes(want), true, `app.js is missing ${want}`);
  }
  assert.equal(appSource.includes("That is not a PDF"), true);
});

test("index.html switches engines with relative URLs and safe CSP", () => {
  assert.equal(indexSource.includes('href="app.css"'), true);
  assert.equal(indexSource.includes('src="engine.js"'), true);
  assert.equal(indexSource.includes('src="app.js"'), true);
  assert.equal(indexSource.includes('href="/app.css"'), false);
  assert.equal(indexSource.includes('src="/app.js"'), false);
  assert.equal(indexSource.indexOf('src="engine.js"') < indexSource.indexOf('src="app.js"'), true);
  const headEnd = indexSource.indexOf("</head>");
  const scripts = indexSource.match(/<script\b[^>]*>/g) || [];
  assert.equal(scripts.length, 2);
  assert.equal(scripts.every((tag) => tag.includes("defer") && tag.includes('blocking="render"')), true);
  assert.ok(indexSource.indexOf("<script") < headEnd);
  assert.ok(indexSource.indexOf('src="app.js"') < headEnd);
  assert.ok(indexSource.indexOf('href="app.css"') < indexSource.indexOf('src="engine.js"'));

  const meta = indexSource.match(/http-equiv="Content-Security-Policy" content="([^"]+)"/);
  assert.ok(meta);
  const policy = meta[1];
  for (const directive of [
    "default-src 'none'",
    "style-src 'self'",
    "script-src 'self' 'wasm-unsafe-eval'",
    "worker-src 'self'",
    "img-src 'self' data:",
    "connect-src 'self'",
    "base-uri 'none'",
    "form-action 'self'",
  ]) {
    assert.equal(policy.includes(directive), true, `missing ${directive}`);
  }
  assert.equal(policy.includes("frame-ancestors"), false);

  const note = indexSource.match(/<p class="note" id="working-note" hidden><\/p>/);
  assert.ok(note);
  assert.ok(indexSource.indexOf('id="working-note"') > indexSource.indexOf('id="elapsed"'));
});

test("_headers mirrors the CSP plus frame-ancestors and server security headers", () => {
  const meta = indexSource.match(/http-equiv="Content-Security-Policy" content="([^"]+)"/)[1];
  assert.equal(headersSource.includes("/*"), true);
  assert.equal(headersSource.includes(`Content-Security-Policy: ${meta}; frame-ancestors 'none'`), true);
  for (const header of [
    "X-Content-Type-Options: nosniff",
    "X-Frame-Options: DENY",
    "Referrer-Policy: no-referrer",
    "Permissions-Policy: camera=(), microphone=(), geolocation=()",
    "Cross-Origin-Opener-Policy: same-origin",
    "Cross-Origin-Resource-Policy: same-origin",
  ]) {
    assert.equal(headersSource.includes(header), true, `missing ${header}`);
  }
});
