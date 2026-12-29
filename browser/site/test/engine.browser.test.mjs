import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import vm from "node:vm";

const ENGINE_SOURCE = fs.readFileSync(new URL("../engine.js", import.meta.url), "utf8");
const BASE = "https://example.test/site/";

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

async function flush(rounds = 50) {
  for (let i = 0; i < rounds; i++) await Promise.resolve();
}

function makeClock() {
  const timers = new Map();
  let now = 0;
  let nextTimer = 1;
  return {
    setTimeout(fn, ms, ...args) {
      const id = nextTimer++;
      timers.set(id, { at: now + ms, fn: () => fn(...args) });
      return id;
    },
    clearTimeout(id) {
      timers.delete(id);
    },
    async tick(ms) {
      now += ms;
      for (;;) {
        const due = [...timers.entries()]
          .filter(([, timer]) => timer.at <= now)
          .sort((a, b) => a[1].at - b[1].at);
        if (due.length === 0) break;
        const [id, timer] = due[0];
        timers.delete(id);
        timer.fn();
        await flush();
      }
    },
    pending() {
      return timers.size;
    },
  };
}

function makeFile({ name = "book.pdf", size = 12, buffers } = {}) {
  const reads = { count: 0 };
  const list = buffers || [Uint8Array.from([1, 2, 3, 4]).buffer];
  const file = {
    name,
    type: "application/pdf",
    size,
    async arrayBuffer() {
      const index = Math.min(reads.count, list.length - 1);
      reads.count++;
      return list[index].slice(0);
    },
  };
  return { file, reads };
}

function wasmResponse() {
  return {
    ok: true,
    status: 200,
    async arrayBuffer() {
      return new Uint8Array([0x00, 0x61, 0x73, 0x6d]).buffer;
    },
  };
}

function makeEnv(options = {}) {
  const hasWorker = Object.prototype.hasOwnProperty.call(options, "Worker");
  const hasWasm = Object.prototype.hasOwnProperty.call(options, "WebAssembly");
  const customFetch = options.fetch;
  const customWorker = hasWorker ? options.Worker : undefined;
  const customWasm = hasWasm ? options.WebAssembly : undefined;
  const fetchCalls = [];
  const fetchDetails = [];
  const compilations = [];
  const compiledModules = [];
  const workers = [];
  const allWorkers = [];
  const clock = makeClock();
  let readCount = 0;

  const fetch = async (url, init) => {
    fetchCalls.push(String(url));
    fetchDetails.push({ url: String(url), init });
    readCount++;
    if (customFetch) return customFetch(String(url), init, readCount);
    return wasmResponse();
  };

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
      allWorkers.push(this);
      workers.push(this);
    }
    postMessage(message, transfer) {
      const record = { message, transfer };
      if (message && message.pdf && typeof message.pdf.byteLength === "number") {
        try {
          record.pdfCopy = Array.from(new Uint8Array(message.pdf));
        } catch {
          record.pdfCopy = null;
        }
      }
      this.messages.push(record);
      if (transfer && transfer.length) {
        for (const item of transfer) {
          if (item && typeof item.transfer === "function") {
            try {
              item.transfer();
            } catch {
              /* already detached */
            }
          }
        }
      }
    }
    terminate() {
      this.terminatedCount++;
    }
    send(data) {
      if (this.onmessage) this.onmessage({ data });
    }
    crash(message = "boom") {
      if (this.onerror) {
        this.onerror({
          message,
          preventDefault() {},
        });
      }
    }
    messageError() {
      if (this.onmessageerror) this.onmessageerror({});
    }
  }

  const wasm = hasWasm
    ? customWasm
    : {
        compile: async (bytes) => {
          compilations.push(bytes);
          const module = { id: compilations.length };
          compiledModules.push(module);
          return module;
        },
      };

  const sandbox = {
    console,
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
    setTimeout: clock.setTimeout,
    clearTimeout: clock.clearTimeout,
    document: { baseURI: BASE },
    fetch,
    Worker: hasWorker ? customWorker : FakeWorker,
    WebAssembly: wasm,
  };
  sandbox.globalThis = sandbox;
  vm.createContext(sandbox);
  vm.runInContext(ENGINE_SOURCE, sandbox, { filename: "engine.js" });

  return {
    engine: sandbox.ReflowEngine,
    fetchCalls,
    fetchDetails,
    clock,
    compilations,
    compiledModules,
    workers,
    allWorkers,
    FakeWorker,
  };
}

test("browser engine preloads only app.wasm and pdfium.wasm and compiles both once", async () => {
  const env = makeEnv();

  assert.equal(env.engine.supported, true);
  assert.deepEqual(env.fetchCalls, [BASE + "app.wasm", BASE + "pdfium.wasm"]);
  assert.equal(env.workers.length, 0);
  assert.equal(env.allWorkers.length, 0);

  await flush();
  assert.deepEqual(env.fetchCalls, [BASE + "app.wasm", BASE + "pdfium.wasm"]);
  assert.equal(env.compilations.length, 2);
  assert.equal(env.workers.length, 0);
});

test("browser engine reports running and done status objects and terminates after done", async () => {
  const env = makeEnv();
  await flush();

  const { file, reads } = makeFile();
  const statuses = [];
  const handle = env.engine.start(file, "", (status) => statuses.push(status));
  assert.equal(handle.waiting, false);
  await flush();

  assert.equal(reads.count, 1);
  assert.equal(env.workers.length, 1);
  const worker = env.workers[0];
  assert.equal(worker.url, BASE + "worker.js");
  assert.equal(worker.options.type, "module");
  assert.deepEqual(Object.keys(worker.options), ["type"]);
  assert.equal(worker.messages.length, 1);

  const sent = worker.messages[0];
  assert.equal(sent.message.type, "convert");
  assert.equal(sent.message.name, "book.pdf");
  assert.equal(sent.message.password, "");
  assert.deepEqual(sent.pdfCopy, [1, 2, 3, 4]);
  assert.equal(sent.transfer.length, 1);
  assert.equal(sent.transfer[0], sent.message.pdf);
  assert.equal(sent.message.modules.app, env.compiledModules[0]);
  assert.equal(sent.message.modules.pdfium, env.compiledModules[1]);

  assert.equal(statuses[0].state, "running");
  assert.equal(statuses[0].stage, "");
  assert.equal(statuses[0].done, 0);
  assert.equal(statuses[0].total, 0);
  assert.equal(statuses[0].kindle, false);

  worker.send({ type: "progress", stage: "reading", done: 1, total: 2 });
  const progress = statuses.at(-1);
  assert.equal(progress.state, "running");
  assert.equal(progress.stage, "reading");
  assert.equal(progress.done, 1);
  assert.equal(progress.total, 2);
  assert.equal(progress.kindle, false);
  assert.equal(worker.terminatedCount, 0);

  worker.send({
    type: "done",
    epub: Uint8Array.from([5, 6, 7]).buffer,
    pages: 2,
    chapters: 3,
    quality: { score: 88, tier: "T2", issues: [] },
  });
  const done = statuses.at(-1);
  assert.equal(done.state, "done");
  assert.equal(done.stage, "done");
  assert.equal(done.done, 2);
  assert.equal(done.total, 2);
  assert.equal(done.pages, 2);
  assert.equal(done.chapters, 3);
  assert.deepEqual(done.quality, { score: 88, tier: "T2", issues: [] });
  assert.equal(done.kindle, false);
  assert.equal(done.epub instanceof Blob, true);
  assert.equal(done.epub.size, 3);
  assert.equal(done.epub.type, "application/epub+zip");
  assert.equal(worker.terminatedCount, 1);

  const count = statuses.length;
  worker.send({ type: "progress", stage: "writing", done: 2, total: 2 });
  worker.send({ type: "error", code: "internal", message: "late" });
  worker.crash("late");
  await flush();
  assert.equal(statuses.length, count);
  assert.equal(worker.terminatedCount, 1);
});

test("browser engine load failure is silent until start, then retried and can retry again", async () => {
  let attempts = 0;
  const env = makeEnv({
    fetch: async (url) => {
      if (url.endsWith("app.wasm")) {
        attempts++;
        if (attempts <= 2) return { ok: false, status: 502, async arrayBuffer() { return new ArrayBuffer(0); } };
      }
      return wasmResponse();
    },
  });

  await flush();
  assert.equal(env.engine.supported, true);
  assert.equal(env.workers.length, 0);
  assert.deepEqual(
    env.fetchCalls.map((url) => new URL(url).pathname),
    ["/site/app.wasm", "/site/pdfium.wasm"]
  );
  assert.equal(env.compilations.length, 1);

  const statuses = [];
  const { file, reads } = makeFile();
  const handle = env.engine.start(file, "", (status) => statuses.push(status));
  assert.equal(handle.waiting, true);
  await flush();

  assert.equal(statuses.length, 1);
  assert.equal(statuses[0].state, "error");
  assert.equal(statuses[0].code, "load");
  assert.equal(statuses[0].error, "The converter didn’t download");
  assert.equal(statuses[0].kindle, false);
  assert.equal(reads.count, 0);
  assert.equal(env.workers.length, 0);

  const retryStatuses = [];
  env.engine.start(file, "", (status) => retryStatuses.push(status));
  await flush();
  assert.equal(env.workers.length, 1);
  assert.equal(reads.count, 1);
  assert.equal(retryStatuses.at(-1).state, "running");
  assert.equal(env.compilations.length, 2);

  env.workers[0].send({ type: "progress", stage: "reading", done: 1, total: 1 });
  env.workers[0].send({ type: "done", epub: new Uint8Array([1]).buffer, pages: 1, chapters: 1, quality: { score: 1 } });
  assert.equal(retryStatuses.at(-1).state, "done");

  assert.deepEqual(
    new Set(env.fetchCalls.map((url) => new URL(url).pathname)),
    new Set(["/site/app.wasm", "/site/pdfium.wasm"])
  );
});

test("browser engine cancel during module download keeps the download and starts no worker", async () => {
  const requests = [];
  let release;
  const pending = new Promise((resolve) => {
    release = resolve;
  });
  const env = makeEnv({
    fetch: async (url) => {
      requests.push(String(url));
      await pending;
      return wasmResponse();
    },
  });

  const statuses = [];
  const { file } = makeFile();
  const handle = env.engine.start(file, "", (status) => statuses.push(status));
  assert.equal(handle.waiting, true);
  handle.cancel();
  release();
  await flush();

  assert.equal(statuses.length, 0);
  assert.equal(env.workers.length, 0);
  assert.equal(env.compilations.length, 2);

  const nextStatuses = [];
  const nextHandle = env.engine.start(file, "", (status) => nextStatuses.push(status));
  assert.equal(nextHandle.waiting, false);
  await flush();
  assert.equal(requests.length, 2);
  assert.equal(env.workers.length, 1);
  assert.equal(nextStatuses[0].state, "running");
});

test("browser engine cancel while reading the file creates no worker and ignores the buffer", async () => {
  const env = makeEnv();
  await flush();

  const pendingBuffer = deferred();
  const reads = { count: 0 };
  const file = {
    name: "book.pdf",
    type: "application/pdf",
    size: 12,
    arrayBuffer() {
      reads.count++;
      return pendingBuffer.promise;
    },
  };

  const statuses = [];
  const handle = env.engine.start(file, "", (status) => statuses.push(status));
  await flush();
  assert.equal(reads.count, 1);
  assert.equal(env.workers.length, 0);

  handle.cancel();
  pendingBuffer.resolve(Uint8Array.from([1, 2, 3]).buffer);
  await flush();

  assert.equal(statuses.length, 0);
  assert.equal(env.workers.length, 0);
});

test("browser engine cancel during conversion terminates the worker and ignores late messages", async () => {
  const env = makeEnv();
  await flush();

  const { file } = makeFile();
  const statuses = [];
  const handle = env.engine.start(file, "", (status) => statuses.push(status));
  await flush();
  const worker = env.workers[0];

  worker.send({ type: "progress", stage: "reading", done: 1, total: 2 });
  const count = statuses.length;
  assert.equal(count, 2);

  handle.cancel();
  assert.equal(worker.terminatedCount, 1);

  worker.send({ type: "progress", stage: "laying out", done: 2, total: 2 });
  worker.send({ type: "error", code: "internal", message: "late" });
  worker.send({ type: "done", epub: new Uint8Array([1]).buffer, pages: 2, chapters: 1, quality: {} });
  worker.crash("late crash");
  worker.messageError();
  await flush();

  assert.equal(statuses.length, count);
  assert.equal(worker.terminatedCount, 1);
});

test("browser engine maps a worker error before any message to load and after a message to internal", async () => {
  const env = makeEnv();
  await flush();

  const { file, reads } = makeFile();

  const earlyCrash = [];
  env.engine.start(file, "", (status) => earlyCrash.push(status));
  await flush();
  const worker1 = env.workers[0];
  assert.equal(reads.count, 1);
  worker1.crash("Error: failed to load script");
  const loadFailure = earlyCrash.at(-1);
  assert.equal(loadFailure.state, "error");
  assert.equal(loadFailure.code, "load");
  assert.equal(loadFailure.error, "The converter didn’t download");
  assert.equal(loadFailure.error.includes("exploded"), false);
  assert.equal(worker1.terminatedCount, 1);

  const earlyMessageError = [];
  env.engine.start(file, "", (status) => earlyMessageError.push(status));
  await flush();
  const worker2 = env.workers[1];
  assert.notEqual(worker2, worker1);
  worker2.messageError();
  assert.equal(earlyMessageError.at(-1).code, "load");
  assert.equal(worker2.terminatedCount, 1);

  const readyStatuses = [];
  env.engine.start(file, "", (status) => readyStatuses.push(status));
  await flush();
  const worker3 = env.workers[2];
  assert.notEqual(worker3, worker2);
  assert.equal(worker3.messages.length, 1);
  const beforeReady = readyStatuses.length;
  worker3.send({ type: "ready" });
  assert.equal(readyStatuses.length, beforeReady);
  assert.equal(worker3.messages[0].message.type, "convert");
  worker3.crash("Error: exploded after ready");
  const crashedAfterReady = readyStatuses.at(-1);
  assert.equal(crashedAfterReady.state, "error");
  assert.equal(crashedAfterReady.code, "internal");
  assert.equal(crashedAfterReady.error, "The converter stopped unexpectedly.");
  assert.equal(worker3.terminatedCount, 1);

  const messageErrorStatuses = [];
  env.engine.start(file, "", (status) => messageErrorStatuses.push(status));
  await flush();
  const worker4 = env.workers[3];
  worker4.send({ type: "ready" });
  worker4.messageError();
  assert.equal(messageErrorStatuses.at(-1).code, "internal");
  assert.equal(worker4.terminatedCount, 1);

  const unknownStatuses = [];
  env.engine.start(file, "", (status) => unknownStatuses.push(status));
  await flush();
  const worker5 = env.workers[4];
  worker5.send({ type: "error", code: "mystery", message: "TypeError: raw exception text" });
  const unknown = unknownStatuses.at(-1);
  assert.equal(unknown.state, "error");
  assert.equal(unknown.code, "internal");
  assert.equal(unknown.error, "The converter stopped unexpectedly.");
  assert.equal(unknown.error.includes("raw"), false);
  assert.equal(worker5.terminatedCount, 1);

  const finalStatuses = [];
  env.engine.start(file, "", (status) => finalStatuses.push(status));
  await flush();
  const worker6 = env.workers[5];
  worker6.send({ type: "ready" });
  worker6.send({ type: "progress", stage: "reading", done: 1, total: 1 });
  worker6.send({ type: "done", epub: new Uint8Array([9]).buffer, pages: 1, chapters: 1, quality: { score: 70 } });
  assert.equal(finalStatuses.at(-1).state, "done");
  assert.equal(finalStatuses.at(-1).epub.size, 1);
  assert.equal(reads.count, 6);
});

test("browser engine asks for a password, re-reads the file and uses a fresh worker on each attempt", async () => {
  const env = makeEnv();
  await flush();

  const { file, reads } = makeFile({
    buffers: [
      Uint8Array.from([1, 2, 3]).buffer,
      Uint8Array.from([4, 5]).buffer,
      Uint8Array.from([6, 7, 8, 9]).buffer,
    ],
  });

  const first = [];
  env.engine.start(file, "", (status) => first.push(status));
  await flush();
  const worker1 = env.workers[0];
  assert.equal(worker1.messages[0].message.password, "");
  assert.deepEqual(worker1.messages[0].pdfCopy, [1, 2, 3]);
  worker1.send({
    type: "error",
    code: "password",
    message: "raw worker detail that must not be shown",
  });
  const prompt = first.at(-1);
  assert.equal(prompt.state, "error");
  assert.equal(prompt.code, "password");
  assert.equal(prompt.error, "This PDF is password-protected. Enter its password to continue.");
  assert.equal(prompt.error.includes("raw"), false);
  assert.equal(worker1.terminatedCount, 1);

  const second = [];
  env.engine.start(file, "wrong", (status) => second.push(status));
  await flush();
  const worker2 = env.workers[1];
  assert.notEqual(worker2, worker1);
  assert.equal(worker2.messages[0].message.password, "wrong");
  assert.deepEqual(worker2.messages[0].pdfCopy, [4, 5]);
  worker2.send({
    type: "error",
    code: "password",
    message: "another raw worker detail",
  });
  const wrong = second.at(-1);
  assert.equal(wrong.state, "error");
  assert.equal(wrong.code, "password");
  assert.equal(wrong.error, "That password did not open the PDF.");
  assert.equal(wrong.error.includes("raw"), false);
  assert.equal(worker2.terminatedCount, 1);

  const third = [];
  env.engine.start(file, "right", (status) => third.push(status));
  await flush();
  const worker3 = env.workers[2];
  assert.equal(worker3.messages[0].message.password, "right");
  assert.deepEqual(worker3.messages[0].pdfCopy, [6, 7, 8, 9]);
  worker3.send({ type: "done", epub: new Uint8Array([1, 2]).buffer, pages: 1, chapters: 1, quality: { score: 90 } });
  assert.equal(third.at(-1).state, "done");
  assert.equal(reads.count, 3);
  assert.equal(env.workers.length, 3);
});

test("browser engine fetches and compiles the two wasm modules once across conversions", async () => {
  const env = makeEnv();
  await flush();

  assert.equal(env.fetchCalls.length, 2);
  assert.equal(env.compilations.length, 2);

  for (let i = 0; i < 3; i++) {
    const { file } = makeFile();
    const statuses = [];
    env.engine.start(file, "", (status) => statuses.push(status));
    await flush();
    const worker = env.workers[env.workers.length - 1];
    assert.equal(worker.messages[0].message.modules.app, env.compiledModules[0]);
    assert.equal(worker.messages[0].message.modules.pdfium, env.compiledModules[1]);
    worker.send({ type: "done", epub: new Uint8Array([i]).buffer, pages: 1, chapters: 1, quality: {} });
    assert.equal(statuses.at(-1).state, "done");
  }

  assert.equal(env.fetchCalls.length, 2);
  assert.deepEqual(new Set(env.fetchCalls), new Set([BASE + "app.wasm", BASE + "pdfium.wasm"]));
  assert.equal(env.compilations.length, 2);
  assert.equal(env.workers.length, 3);
});

test("browser engine reports unsupported when WebAssembly or module workers are missing", async () => {
  const noWasm = makeEnv({ WebAssembly: undefined });
  assert.equal(noWasm.engine.supported, false);
  assert.equal(noWasm.fetchCalls.length, 0);
  assert.equal(noWasm.workers.length, 0);

  const noWorker = makeEnv({ Worker: undefined });
  assert.equal(noWorker.engine.supported, false);
  assert.equal(noWorker.fetchCalls.length, 0);
  assert.equal(noWorker.workers.length, 0);

  const legacyWorkers = [];
  class NoModuleWorker {
    constructor(url) {
      this.url = String(url);
      this.terminatedCount = 0;
      legacyWorkers.push(this);
    }
    terminate() {
      this.terminatedCount++;
    }
  }
  const noModule = makeEnv({ Worker: NoModuleWorker });
  assert.equal(noModule.engine.supported, false);
  assert.equal(noModule.fetchCalls.length, 0);
  assert.equal(legacyWorkers.length, 1);
  assert.equal(legacyWorkers[0].terminatedCount, 1);

  const statuses = [];
  const { file, reads } = makeFile();
  noWorker.engine.start(file, "", (status) => statuses.push(status));
  assert.equal(statuses.length, 1);
  assert.equal(statuses[0].state, "error");
  assert.equal(statuses[0].code, "unsupported");
  assert.equal(reads.count, 0);
});

test("browser engine maps a throwing worker constructor or module clone failure to unsupported", async () => {
  class ThrowingForWorker {
    constructor(url, options) {
      const type = options && options.type;
      if (type === "module") throw new Error("constructor failed");
      throw new Error("unexpected options");
    }
    terminate() {}
  }
  const env = makeEnv({ Worker: ThrowingForWorker });
  assert.equal(env.engine.supported, true);
  await flush();

  const { file } = makeFile();
  const statuses = [];
  env.engine.start(file, "", (status) => statuses.push(status));
  await flush();
  const failed = statuses.at(-1);
  assert.equal(failed.state, "error");
  assert.equal(failed.code, "unsupported");
  assert.equal(failed.error, "This browser can’t run the converter");

  const env2 = makeEnv();
  await flush();
  env2.FakeWorker.prototype.postMessage = function postMessage() {
    if (this.url.endsWith("worker.js")) {
      const error = new Error("could not clone");
      error.name = "DataCloneError";
      throw error;
    }
  };
  const next = [];
  const handle = env2.engine.start(makeFile().file, "", (status) => next.push(status));
  await flush();
  const cloneFailed = next.at(-1);
  assert.equal(cloneFailed.state, "error");
  assert.equal(cloneFailed.code, "unsupported");
  assert.equal(handle.waiting, false);
  assert.equal(env2.workers[0].terminatedCount, 1);
  assert.equal(env2.workers[0].messages.length, 0);
});

test("browser engine rejects a file over 100 MB before reading it", async () => {
  const env = makeEnv();
  await flush();

  let read = false;
  const file = {
    name: "huge.pdf",
    type: "application/pdf",
    size: 100 * 1024 * 1024 + 1,
    async arrayBuffer() {
      read = true;
      return new ArrayBuffer(0);
    },
  };
  const statuses = [];
  const handle = env.engine.start(file, "", (status) => statuses.push(status));
  assert.equal(handle.waiting, false);
  assert.equal(statuses.length, 1);
  assert.equal(statuses[0].state, "error");
  assert.equal(statuses[0].code, "too-large");
  assert.equal(read, false);
  assert.equal(env.workers.length, 0);
});


test("browser engine keeps the server wording for too-many-pages and invalid", async () => {
  const env = makeEnv();
  await flush();
  const { file } = makeFile();

  const tooManyStatuses = [];
  env.engine.start(file, "", (status) => tooManyStatuses.push(status));
  await flush();
  env.workers[0].send({ type: "error", code: "too-many-pages", message: "raw page detail" });
  assert.equal(tooManyStatuses.at(-1).state, "error");
  assert.equal(tooManyStatuses.at(-1).code, "too-many-pages");
  assert.equal(tooManyStatuses.at(-1).error, "This PDF has more than the 1000 page limit.");

  const invalidStatuses = [];
  env.engine.start(file, "", (status) => invalidStatuses.push(status));
  await flush();
  env.workers[1].send({ type: "error", code: "invalid", message: "raw parse detail" });
  assert.equal(invalidStatuses.at(-1).state, "error");
  assert.equal(invalidStatuses.at(-1).code, "invalid");
  assert.equal(invalidStatuses.at(-1).error, "This file is not a readable PDF.");
});


test("browser engine makes one fetch per module for a fast response and leaves no timers", async () => {
  const env = makeEnv();
  await flush();

  assert.deepEqual(env.fetchCalls, [BASE + "app.wasm", BASE + "pdfium.wasm"]);
  assert.equal(env.compilations.length, 2);
  assert.equal(env.clock.pending(), 0);
  assert.equal(env.fetchDetails[0].init.cache, undefined);
  assert.equal(env.fetchDetails[1].init.cache, undefined);
});

test("browser engine rescues a stalled first attempt with a second and aborts the first", async () => {
  const appCalls = [];
  const env = makeEnv({
    fetch: (url, init) => {
      if (!url.endsWith("app.wasm")) return wasmResponse();
      appCalls.push({ init, signal: init && init.signal });
      if (appCalls.length === 1) return deferred().promise;
      return wasmResponse();
    },
  });
  await flush();

  assert.equal(appCalls.length, 1);
  assert.equal(env.clock.pending(), 1);
  await env.clock.tick(5000);

  assert.equal(appCalls.length, 2);
  assert.equal(appCalls[0].init.cache, undefined);
  assert.equal(appCalls[1].init.cache, "no-store");
  assert.equal(appCalls[0].signal.aborted, true);
  assert.equal(appCalls[1].signal.aborted, false);
  assert.equal(env.compilations.length, 2);
  assert.equal(env.clock.pending(), 0);
});

test("browser engine starts at most three attempts and lets a late winner finish", async () => {
  const appCalls = [];
  const env = makeEnv({
    fetch: (url, init) => {
      if (!url.endsWith("app.wasm")) return wasmResponse();
      const call = deferred();
      appCalls.push({ init, signal: init && init.signal, call });
      return call.promise;
    },
  });
  await flush();

  assert.equal(appCalls.length, 1);
  await env.clock.tick(5000);
  assert.equal(appCalls.length, 2);
  await env.clock.tick(5000);
  assert.equal(appCalls.length, 3);
  assert.equal(appCalls[1].init.cache, "no-store");
  assert.equal(appCalls[2].init.cache, "no-store");
  assert.equal(env.clock.pending(), 0);

  await env.clock.tick(20000);
  assert.equal(appCalls.length, 3);

  appCalls[0].call.resolve(wasmResponse());
  await flush();

  assert.equal(env.compilations.length, 2);
  assert.equal(appCalls[0].signal.aborted, false);
  assert.equal(appCalls[1].signal.aborted, true);
  assert.equal(appCalls[2].signal.aborted, true);
  assert.equal(env.clock.pending(), 0);
});

test("browser engine fails at once on a failed first attempt with no retry", async () => {
  let appCalls = 0;
  const env = makeEnv({
    fetch: (url) => {
      if (!url.endsWith("app.wasm")) return wasmResponse();
      appCalls++;
      return Promise.reject(new Error("offline"));
    },
  });
  await flush();

  assert.equal(appCalls, 1);
  assert.equal(env.compilations.length, 1);
  assert.equal(env.clock.pending(), 0);
  await env.clock.tick(20000);
  assert.equal(appCalls, 1);

  const statuses = [];
  env.engine.start(makeFile().file, "", (status) => statuses.push(status));
  await flush();
  assert.equal(appCalls, 2);
  assert.equal(statuses.at(-1).state, "error");
  assert.equal(statuses.at(-1).code, "load");
  assert.equal(env.clock.pending(), 0);
});

test("browser engine keeps waiting when one attempt fails while another is pending and then succeeds", async () => {
  const appCalls = [];
  const env = makeEnv({
    fetch: (url, init) => {
      if (!url.endsWith("app.wasm")) return wasmResponse();
      const call = deferred();
      appCalls.push({ init, signal: init && init.signal, call });
      return call.promise;
    },
  });
  await flush();
  await env.clock.tick(5000);
  assert.equal(appCalls.length, 2);

  appCalls[1].call.resolve({ ok: false, status: 502, async arrayBuffer() { return new ArrayBuffer(0); } });
  await flush();
  assert.equal(appCalls.length, 2);
  assert.equal(env.clock.pending(), 1);

  appCalls[0].call.resolve(wasmResponse());
  await flush();
  assert.equal(env.compilations.length, 2);
  assert.equal(appCalls[0].signal.aborted, false);
  assert.equal(appCalls[1].signal.aborted, true);
  assert.equal(env.clock.pending(), 0);
});

test("browser engine keeps a pending later attempt when the first one fails", async () => {
  const appCalls = [];
  const env = makeEnv({
    fetch: (url, init) => {
      if (!url.endsWith("app.wasm")) return wasmResponse();
      const call = deferred();
      appCalls.push({ init, signal: init && init.signal, call });
      return call.promise;
    },
  });
  await flush();
  await env.clock.tick(5000);
  assert.equal(appCalls.length, 2);

  appCalls[0].call.reject(new Error("network"));
  await flush();
  assert.equal(appCalls.length, 2);
  assert.equal(env.clock.pending(), 1);

  appCalls[1].call.resolve(wasmResponse());
  await flush();
  assert.equal(env.compilations.length, 2);
  assert.equal(appCalls[0].signal.aborted, true);
  assert.equal(appCalls[1].signal.aborted, false);
  assert.equal(env.clock.pending(), 0);
});

test("browser engine leaves the winning response un-aborted while its body loads", async () => {
  const body = deferred();
  let appCall = null;
  const env = makeEnv({
    fetch: (url, init) => {
      if (!url.endsWith("app.wasm")) return wasmResponse();
      appCall = { init, signal: init && init.signal };
      return {
        ok: true,
        status: 200,
        arrayBuffer() {
          return body.promise;
        },
      };
    },
  });
  await flush();

  assert.ok(appCall);
  assert.equal(appCall.signal.aborted, false);
  assert.equal(env.clock.pending(), 0);
  await env.clock.tick(20000);
  assert.equal(env.fetchCalls.filter((url) => url.endsWith("app.wasm")).length, 1);
  assert.equal(appCall.signal.aborted, false);

  body.resolve(new Uint8Array([0x00, 0x61, 0x73, 0x6d]).buffer);
  await flush();
  assert.equal(env.compilations.length, 2);
  assert.equal(appCall.signal.aborted, false);
  assert.equal(env.clock.pending(), 0);
});
