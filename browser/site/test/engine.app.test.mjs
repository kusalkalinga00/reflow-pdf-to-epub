import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import vm from "node:vm";

const repo = new URL("../../../", import.meta.url);
const APP_SOURCE = fs.readFileSync(new URL("internal/web/static/app.js", repo), "utf8");
const BROWSER_ENGINE_SOURCE = fs.readFileSync(new URL("browser/site/engine.js", repo), "utf8");

async function flush(rounds = 50) {
  for (let i = 0; i < rounds; i++) await Promise.resolve();
}

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function loadBrowserCopy() {
  class ProbeWorker {
    constructor(url, options) {
      const type = options && options.type;
      this.url = String(url);
      this.type = type;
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
    Worker: ProbeWorker,
    WebAssembly: { compile: async () => ({}) },
    fetch: async () => ({
      ok: true,
      async arrayBuffer() {
        return new Uint8Array([0]).buffer;
      },
    }),
  };
  sandbox.globalThis = sandbox;
  vm.createContext(sandbox);
  vm.runInContext(BROWSER_ENGINE_SOURCE, sandbox, { filename: "engine.js" });
  return sandbox.ReflowEngine.copy;
}

function makeElement(id, tag = "div") {
  const listeners = new Map();
  const attrs = new Map();
  const classes = new Set();
  const element = {
    id,
    tagName: tag.toUpperCase(),
    hidden: false,
    textContent: "",
    value: "",
    max: 0,
    dataset: {},
    children: [],
    files: null,
    focused: false,
    clicked: 0,
    removed: false,
    classList: {
      add(name) {
        classes.add(name);
      },
      remove(name) {
        classes.delete(name);
      },
      toggle(name, force) {
        if (force === undefined) {
          if (classes.has(name)) classes.delete(name);
          else classes.add(name);
        } else if (force) classes.add(name);
        else classes.delete(name);
      },
      contains(name) {
        return classes.has(name);
      },
    },
    addEventListener(event, fn) {
      if (!listeners.has(event)) listeners.set(event, []);
      listeners.get(event).push(fn);
    },
    dispatch(event, payload = {}) {
      let prevented = false;
      const data = {
        preventDefault() {
          prevented = true;
        },
        ...payload,
      };
      for (const fn of listeners.get(event) || []) fn(data);
      return { prevented, data };
    },
    setAttribute(name, value) {
      attrs.set(name, String(value));
    },
    removeAttribute(name) {
      attrs.delete(name);
    },
    getAttribute(name) {
      return attrs.has(name) ? attrs.get(name) : null;
    },
    focus() {
      this.focused = true;
    },
    click() {
      this.clicked++;
    },
    closest() {
      return this.parentLine || null;
    },
    querySelector(selector) {
      return this.queries?.get(selector) || null;
    },
    querySelectorAll(selector) {
      return this.queryAlls?.get(selector) || [];
    },
    appendChild(child) {
      this.children.push(child);
      child.parent = this;
      return child;
    },
    append(...children) {
      for (const child of children) this.appendChild(child);
    },
    replaceChildren(...children) {
      this.children = children;
    },
    remove() {
      this.removed = true;
    },
  };
  return element;
}

function createDom() {
  const ids = {};
  const names = [
    "stage",
    "view-idle",
    "view-working",
    "view-password",
    "view-failed",
    "view-result",
    "status",
    "file",
    "working-file",
    "working-size",
    "working-title",
    "steps",
    "elapsed",
    "working-note",
    "cancel",
    "working-art",
    "working-map",
    "pagemap",
    "progress",
    "password-file",
    "password-size",
    "password-form",
    "password",
    "password-message",
    "failed-file",
    "failed-size",
    "failed-title",
    "failed-hint",
    "failed-choose",
    "retry",
    "result-file",
    "result-size",
    "facts",
    "download",
    "kindle",
    "kindle-note",
    "kindle-label",
    "kindle-busy",
    "score",
    "tier",
    "warnings",
    "carried",
    "carried-list",
  ];
  for (const name of names) ids[name] = makeElement(name);
  ids["view-working"].hidden = true;
  ids["view-password"].hidden = true;
  ids["view-failed"].hidden = true;
  ids["view-result"].hidden = true;
  ids["working-note"].hidden = true;
  ids["working-map"].hidden = true;
  ids["retry"].hidden = true;
  ids["kindle-note"].hidden = true;
  ids["kindle"].hidden = true;
  ids["kindle-busy"].setAttribute("aria-hidden", "true");
  ids["failed-choose"].setAttribute("data-choose", "");

  for (let i = 0; i < 4; i++) {
    const step = makeElement("step-" + i, "li");
    ids.steps.appendChild(step);
  }

  const idleNote = makeElement("idle-note", "p");
  const footer = makeElement("footer", "p");
  const failedFileLine = makeElement("failed-file-line", "p");
  ids["failed-file"].parentLine = failedFileLine;
  const failedActions = makeElement("failed-actions");
  const actionButtons = [
    makeElement("choose-idle", "button"),
    makeElement("choose-password", "button"),
    ids["failed-choose"],
    makeElement("choose-result", "button"),
  ];
  for (const button of actionButtons) button.setAttribute("data-choose", "");

  const headings = {
    idle: makeElement("idle-title", "h1"),
    working: ids["working-title"],
    password: makeElement("password-title", "h2"),
    failed: ids["failed-title"],
    result: makeElement("result-title", "h2"),
  };
  for (const [name, view] of Object.entries({
    idle: ids["view-idle"],
    working: ids["view-working"],
    password: ids["view-password"],
    failed: ids["view-failed"],
    result: ids["view-result"],
  })) {
    view.queries = new Map([["h1, h2", headings[name]]]);
  }
  ids["view-idle"].queries.set(".note", idleNote);
  ids["view-failed"].queries.set(".actions", failedActions);
  ids["view-failed"].queries.set("[data-choose]", ids["failed-choose"]);

  const windowListeners = new Map();
  const intervals = [];
  const timeouts = [];
  let nextTimer = 1;
  const window = {
    addEventListener(event, fn) {
      if (!windowListeners.has(event)) windowListeners.set(event, []);
      windowListeners.get(event).push(fn);
    },
    dispatch(event, payload = {}) {
      let prevented = false;
      const data = {
        preventDefault() {
          prevented = true;
        },
        ...payload,
      };
      for (const fn of windowListeners.get(event) || []) fn(data);
      return { prevented, data };
    },
    setInterval(fn, ms) {
      const id = nextTimer++;
      intervals.push({ id, fn, ms });
      return id;
    },
    clearInterval(id) {
      const index = intervals.findIndex((item) => item.id === id);
      if (index >= 0) intervals.splice(index, 1);
    },
    setTimeout(fn, ms) {
      const id = nextTimer++;
      timeouts.push({ id, fn, ms });
      return id;
    },
  };

  const document = {
    title: "Reflow: PDF to EPUB 3",
    baseURI: "https://example.test/site/",
    body: makeElement("body", "body"),
    getElementById(id) {
      return ids[id] || (ids[id] = makeElement(id));
    },
    querySelector(selector) {
      if (selector === "#view-idle .note") return idleNote;
      if (selector === ".foot p") return footer;
      return null;
    },
    querySelectorAll(selector) {
      if (selector === "[data-choose]") return actionButtons;
      return [];
    },
    createElement(tag) {
      return makeElement("", tag);
    },
    createDocumentFragment() {
      return makeElement("fragment");
    },
  };

  return {
    ids,
    document,
    window,
    idleNote,
    footer,
    failedFileLine,
    failedActions,
    actionButtons,
    headings,
    intervals,
    timeouts,
    windowListeners,
    fileInput: ids.file,
    chooseFile(file) {
      ids.file.files = [file];
      return ids.file.dispatch("change");
    },
    drop(file, types = ["Files"]) {
      const dataTransfer = { types, files: file ? [file] : [], dropEffect: "none" };
      window.dispatch("dragenter", { dataTransfer });
      window.dispatch("dragover", { dataTransfer });
      return window.dispatch("drop", { dataTransfer });
    },
  };
}

function bookFile(name = "book.pdf", type = "application/pdf") {
  return {
    name,
    type,
    size: 1234,
    async arrayBuffer() {
      return Uint8Array.from([1, 2, 3, 4]).buffer;
    },
  };
}

function wasmResponse() {
  return {
    ok: true,
    status: 200,
    async arrayBuffer() {
      return Uint8Array.from([0, 97, 115, 109]).buffer;
    },
  };
}

function createSandbox(dom, engineOptions = {}) {
  class FakeWorker {
    constructor(url, options) {
      const type = options && options.type;
      this.url = String(url);
      this.options = { type };
      this.messages = [];
      this.terminatedCount = 0;
      this.onmessage = null;
      this.onerror = null;
      this.onmessageerror = null;
      if (engineOptions.onWorker) engineOptions.onWorker(this);
      engineOptions.workers?.push(this);
    }
    postMessage(message, transfer) {
      this.messages.push({ message, transfer });
      if (engineOptions.onPostMessage) engineOptions.onPostMessage(this, message, transfer);
    }
    terminate() {
      this.terminatedCount++;
    }
  }
  const hasWorker = Object.prototype.hasOwnProperty.call(engineOptions, "Worker");
  const WorkerClass = hasWorker ? engineOptions.Worker : FakeWorker;
  const fetchImpl = engineOptions.fetch || (async () => wasmResponse());
  const fetchCalls = [];
  const fetch = async (url, init) => {
    fetchCalls.push(String(url));
    return fetchImpl(String(url), init);
  };
  class FakeURL extends URL {}
  FakeURL.createObjectURL = () => "blob:test";
  FakeURL.revokeObjectURL = () => {};

  const hasWasm = Object.prototype.hasOwnProperty.call(engineOptions, "WebAssembly");
  const sandbox = {
    console,
    Date,
    document: dom.document,
    window: dom.window,
    URL: FakeURL,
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
    fetch,
    Worker: WorkerClass,
    WebAssembly: hasWasm
      ? engineOptions.WebAssembly
      : {
          compile: async (bytes) => ({ bytes }),
        },
    setTimeout,
    clearTimeout,
  };
  sandbox.globalThis = sandbox;
  vm.createContext(sandbox);
  if (!engineOptions.fakeEngine) {
    vm.runInContext(BROWSER_ENGINE_SOURCE, sandbox, { filename: "engine.js" });
    if (engineOptions.onEngine) engineOptions.onEngine(sandbox.ReflowEngine);
  } else {
    sandbox.ReflowEngine = engineOptions.fakeEngine;
  }
  vm.runInContext(APP_SOURCE, sandbox, { filename: "app.js" });
  return { sandbox, fetchCalls };
}

test("app shows the file line and Choose another PDF for an unsupported failure during a run", async () => {
  const dom = createDom();
  class ThrowingWorker {
    constructor(url, options) {
      const type = options && options.type;
      this.url = String(url);
      this.options = { type };
      if (this.url.endsWith("/worker.js")) throw new Error("constructor failed");
    }
    postMessage() {}
    terminate() {}
  }
  const env = createSandbox(dom, { Worker: ThrowingWorker });
  await flush();

  dom.chooseFile(bookFile());
  await flush();

  assert.equal(dom.ids["view-failed"].hidden, false);
  assert.equal(dom.ids["failed-title"].textContent, "This browser can’t run the converter");
  assert.equal(
    dom.ids["failed-hint"].textContent,
    "Update your browser, or open this page in a current version of Chrome, Edge, Firefox or Safari."
  );
  assert.equal(dom.failedFileLine.hidden, false);
  assert.equal(dom.ids["failed-file"].textContent, "book.pdf");
  assert.equal(dom.failedActions.hidden, false);
  assert.equal(dom.ids["failed-choose"].hidden, false);
  assert.equal(dom.ids.retry.hidden, true);
  assert.equal(env.sandbox.ReflowEngine.supported, true);
});


test("app treats an unknown failure code exactly like internal, including retry", async () => {
  const copy = loadBrowserCopy();
  let started = null;
  const fakeEngine = {
    supported: true,
    copy,
    start(file, password, onStatus) {
      const handle = { cancel() {} };
      started = { file, password, onStatus, handle };
      return handle;
    },
  };
  const dom = createDom();
  createSandbox(dom, { fakeEngine });
  dom.chooseFile(bookFile());
  await flush();
  assert.ok(started);

  started.onStatus({ state: "error", code: "some-new-code", error: "raw exception text" });
  await flush();

  assert.equal(dom.ids["view-failed"].hidden, false);
  assert.equal(dom.ids["failed-title"].textContent, "The conversion stopped");
  assert.equal(
    dom.ids["failed-hint"].textContent,
    "This device may have run out of memory. Close other tabs and try again, split the PDF, or use a computer."
  );
  assert.equal(dom.ids["failed-hint"].textContent.includes("raw"), false);
  assert.equal(dom.ids.retry.hidden, false);
  assert.equal(dom.failedFileLine.hidden, false);
  assert.equal(dom.ids["failed-choose"].hidden, false);
});


test("app ignores the handle from a synchronous failed start and leaves the failed view current", async () => {
  const copy = loadBrowserCopy();
  let cancelCalls = 0;
  let handleReturned = false;
  const fakeEngine = {
    supported: true,
    copy,
    start(file, password, onStatus) {
      onStatus({ state: "error", code: "too-large", error: "" });
      const handle = {
        waiting: true,
        cancel() {
          cancelCalls++;
        },
      };
      handleReturned = true;
      return handle;
    },
  };
  const dom = createDom();
  createSandbox(dom, { fakeEngine });
  dom.chooseFile(bookFile());

  assert.equal(handleReturned, true);
  assert.equal(dom.ids["view-working"].hidden, true);
  assert.equal(dom.ids["view-failed"].hidden, false);
  assert.equal(dom.ids["failed-title"].textContent, "This PDF is larger than the 100 MB limit");
  assert.equal(dom.ids["working-note"].hidden, true);

  dom.ids.cancel.dispatch("click");
  assert.equal(cancelCalls, 0);
});


test("app does not let a stale start replace the active run after a nested choice", async () => {
  const copy = loadBrowserCopy();
  const dom = createDom();
  let starts = 0;
  let firstHandle = null;
  let secondHandle = null;

  const fakeEngine = {
    supported: true,
    copy,
    start(file, password, onStatus) {
      starts++;
      if (starts === 1) {
        onStatus({ state: "error", code: "internal", error: "" });
        dom.chooseFile(bookFile("second.pdf"));
        firstHandle = {
          waiting: false,
          cancel() {
            firstHandle.canceled = (firstHandle.canceled || 0) + 1;
          },
        };
        return firstHandle;
      }
      secondHandle = {
        waiting: false,
        cancel() {
          secondHandle.canceled = (secondHandle.canceled || 0) + 1;
        },
      };
      return secondHandle;
    },
  };

  createSandbox(dom, { fakeEngine });
  dom.chooseFile(bookFile("first.pdf"));
  assert.equal(starts, 2);
  assert.equal(dom.ids["working-file"].textContent, "second.pdf");
  assert.equal(dom.ids["view-working"].hidden, false);

  dom.ids.cancel.dispatch("click");
  assert.equal(secondHandle.canceled, 1);
  assert.equal(firstHandle.canceled, undefined);
});


test("app applies the browser copy synchronously before the idle view is shown", () => {
  const dom = createDom();
  createSandbox(dom);

  assert.equal(
    dom.idleNote.textContent,
    "Or drop it anywhere on this page. Up to 100 MB and 1,000 pages. Very large books can run out of memory."
  );
  assert.equal(dom.footer.textContent, "Converted in your browser. Your PDF is never uploaded.");
  assert.equal(dom.ids.steps.children[0].textContent, "Open");
  assert.equal(dom.ids["working-title"].textContent, "Opening the file…");
  assert.equal(dom.ids["working-note"].hidden, true);
  assert.equal(dom.ids["view-idle"].hidden, false);
});

test("app shows the waiting heading and note until the converter is ready, then converts", async () => {
  const dom = createDom();
  const pending = [];
  const fetch = (url) =>
    new Promise((resolve) => {
      pending.push(() => resolve(wasmResponse()));
    });
  const workers = [];
  const env = createSandbox(dom, { fetch, onWorker: (worker) => workers.push(worker) });

  dom.chooseFile(bookFile());
  assert.equal(dom.ids["view-working"].hidden, false);
  assert.equal(dom.ids["working-title"].textContent, "Loading the converter…");
  assert.equal(dom.document.title, "Loading the converter… · book.pdf");
  assert.equal(
    dom.ids["working-note"].textContent,
    "About 8 MB on your first visit. Your PDF stays on your device."
  );
  assert.equal(dom.ids["working-note"].hidden, false);
  assert.equal(dom.ids.status.textContent, "Loading the converter.");
  assert.equal(dom.ids.steps.children[0].classList.contains("is-now"), true);
  assert.equal(dom.ids.steps.children[0].getAttribute("aria-current"), "step");
  assert.equal(dom.ids["working-art"].hidden, false);
  assert.equal(dom.ids["working-map"].hidden, true);
  assert.equal(dom.ids.elapsed.textContent, "0:00 elapsed");
  assert.equal(dom.intervals.length, 1);

  assert.equal(pending.length, 2);
  for (const resolve of pending) resolve();
  await flush();

  assert.equal(workers.length, 1);
  assert.equal(workers[0].messages.length, 1);
  assert.equal(dom.ids["working-title"].textContent, "Opening the file…");
  assert.equal(dom.document.title, "Opening the file… · book.pdf");
  assert.equal(
    dom.ids["working-note"].textContent,
    "Keep this tab open. Large books take longer, especially on phones."
  );
  assert.equal(dom.ids["working-note"].hidden, false);
  assert.equal(dom.ids.steps.children[0].classList.contains("is-done"), true);
  assert.equal(dom.ids.steps.children[1].classList.contains("is-now"), true);
});

test("app shows unsupported at load, hides file and buttons, and ignores drops", () => {
  const dom = createDom();
  let startCalls = 0;
  const env = createSandbox(dom, {
    WebAssembly: undefined,
    onEngine(engine) {
      const start = engine.start;
      engine.start = (...args) => {
        startCalls++;
        return start(...args);
      };
    },
  });

  assert.equal(env.sandbox.ReflowEngine.supported, false);
  assert.equal(dom.ids["view-failed"].hidden, false);
  assert.equal(dom.ids["failed-title"].textContent, "This browser can’t run the converter");
  assert.equal(
    dom.ids["failed-hint"].textContent,
    "Update your browser, or open this page in a current version of Chrome, Edge, Firefox or Safari."
  );
  assert.equal(dom.failedFileLine.hidden, true);
  assert.equal(dom.failedActions.hidden, true);
  assert.equal(dom.ids["failed-choose"].hidden, true);
  assert.equal(dom.ids.retry.hidden, true);

  dom.window.dispatch("dragenter", {
    dataTransfer: { types: ["Files"], files: [bookFile()] },
  });
  assert.equal(dom.ids.stage.classList.contains("is-over"), false);
  dom.drop(bookFile());
  assert.equal(dom.ids.stage.classList.contains("is-over"), false);
  assert.equal(startCalls, 0);
  assert.equal(dom.ids["view-failed"].hidden, false);
  assert.equal(dom.ids["view-working"].hidden, true);
  assert.equal(env.fetchCalls.length, 0);
});

test("retry after a load failure reuses the file and already-entered password", async () => {
  const copy = loadBrowserCopy();
  const starts = [];
  const fakeEngine = {
    supported: true,
    copy,
    start(file, password, onStatus) {
      const record = { file, password, onStatus, canceled: 0 };
      record.handle = {
        waiting: false,
        cancel() {
          record.canceled++;
        },
      };
      starts.push(record);
      return record.handle;
    },
  };
  const file = bookFile("locked.pdf");
  const dom = createDom();
  createSandbox(dom, { fakeEngine });

  dom.chooseFile(file);
  assert.equal(starts.length, 1);
  assert.equal(starts[0].password, "");
  starts[0].onStatus({
    state: "error",
    code: "password",
    error: "This PDF is password-protected. Enter its password to continue.",
  });
  await flush();
  assert.equal(dom.ids["view-password"].hidden, false);
  assert.equal(dom.ids["password-message"].hidden, true);

  dom.ids.password.value = "hunter2";
  dom.ids["password-form"].dispatch("submit");
  await flush();
  assert.equal(starts.length, 2);
  assert.equal(starts[1].password, "hunter2");
  assert.equal(starts[1].file, file);
  assert.equal(dom.ids["view-password"].hidden, true);

  starts[1].onStatus({ state: "error", code: "load", error: "The converter didn’t download" });
  await flush();
  assert.equal(dom.ids["view-failed"].hidden, false);
  assert.equal(dom.ids["failed-title"].textContent, "The converter didn’t download");
  assert.equal(
    dom.ids["failed-hint"].textContent,
    "Check your connection, then try again. Your PDF was not uploaded."
  );
  assert.equal(dom.failedFileLine.hidden, false);
  assert.equal(dom.ids["failed-file"].textContent, "locked.pdf");
  assert.equal(dom.failedActions.hidden, false);
  assert.equal(dom.ids["failed-choose"].hidden, false);
  assert.equal(dom.ids.retry.hidden, false);

  dom.ids.retry.dispatch("click");
  await flush();
  assert.equal(starts.length, 3);
  assert.equal(starts[2].file, file);
  assert.equal(starts[2].password, "hunter2");
  assert.equal(dom.ids["view-working"].hidden, false);
  assert.equal(dom.ids["view-password"].hidden, true);
  assert.equal(dom.ids["view-failed"].hidden, true);
});
