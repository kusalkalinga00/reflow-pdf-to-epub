import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import vm from "node:vm";

const ENGINE_SOURCE = fs.readFileSync(
  new URL("../../../internal/web/static/engine.js", import.meta.url),
  "utf8"
);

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

function jsonResponse(status, body) {
  return {
    ok: status >= 200 && status < 300,
    status,
    async json() {
      return body;
    },
    async blob() {
      throw new Error("not a blob response");
    },
  };
}

function brokenJsonResponse(status) {
  return {
    ok: status >= 200 && status < 300,
    status,
    async json() {
      throw new SyntaxError("not JSON");
    },
    async blob() {
      throw new Error("not a blob response");
    },
  };
}

function blobResponse(status, blob) {
  return {
    ok: status >= 200 && status < 300,
    status,
    async json() {
      throw new SyntaxError("not JSON");
    },
    async blob() {
      return blob;
    },
  };
}

function makeServerEnv(fetchImpl) {
  const calls = [];
  const timers = new Map();
  let now = 0;
  let nextTimer = 1;

  const clock = {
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

  const fetch = async (url, init = {}) => {
    const call = {
      url: String(url),
      method: init.method || "GET",
      body: init.body,
      cache: init.cache,
    };
    calls.push(call);
    return fetchImpl(call);
  };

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
    fetch,
    setTimeout: clock.setTimeout,
    clearTimeout: clock.clearTimeout,
  };
  sandbox.globalThis = sandbox;
  vm.createContext(sandbox);
  vm.runInContext(ENGINE_SOURCE, sandbox, { filename: "engine.js" });

  return { engine: sandbox.ReflowEngine, calls, clock };
}

function bookFile(name = "book.pdf") {
  return new File([new Uint8Array([1, 2, 3, 4])], name, { type: "application/pdf" });
}

test("server engine emits queued, running and done statuses through the 400 ms poll", async () => {
  let gets = 0;
  const env = makeServerEnv(async (call) => {
    if (call.url === "/api/jobs" && call.method === "POST") {
      return jsonResponse(202, { id: "job-1", state: "queued" });
    }
    if (call.url === "/api/jobs/job-1" && call.method === "GET") {
      gets++;
      if (gets === 1) {
        return jsonResponse(200, {
          id: "job-1",
          state: "running",
          stage: "reading",
          done: 1,
          total: 2,
          pages: 2,
        });
      }
      return jsonResponse(200, {
        id: "job-1",
        state: "done",
        stage: "done",
        done: 2,
        total: 2,
        pages: 2,
        chapters: 3,
        quality: { score: 88, tier: "T2", issues: [] },
        kindle: true,
      });
    }
    if (call.url === "/api/jobs/job-1/epub" && call.method === "GET") {
      return blobResponse(200, new Blob(["epub bytes"], { type: "application/epub+zip" }));
    }
    throw new Error("unexpected request " + call.method + " " + call.url);
  });

  const statuses = [];
  const handle = env.engine.start(bookFile(), "", (status) => statuses.push(status));
  await flush();

  assert.equal(statuses.length, 1);
  assert.equal(statuses[0].id, "job-1");
  assert.equal(statuses[0].state, "queued");
  assert.equal(handle.id, "job-1");
  assert.equal(env.calls.length, 1);
  assert.equal(env.calls[0].method, "POST");
  assert.equal(env.calls[0].url, "/api/jobs");
  assert.equal(env.clock.pending(), 1);

  await env.clock.tick(399);
  assert.equal(env.calls.length, 1);
  await env.clock.tick(1);

  assert.equal(env.calls.length, 2);
  assert.equal(env.calls[1].method, "GET");
  assert.equal(env.calls[1].url, "/api/jobs/job-1");
  assert.equal(env.calls[1].cache, "no-store");
  assert.equal(statuses.length, 2);
  assert.equal(statuses[1].state, "running");
  assert.equal(statuses[1].stage, "reading");
  assert.equal(statuses[1].done, 1);
  assert.equal(statuses[1].total, 2);

  await env.clock.tick(400);
  await flush();

  assert.equal(env.calls.length, 4);
  assert.equal(env.calls[2].url, "/api/jobs/job-1");
  assert.equal(env.calls[3].url, "/api/jobs/job-1/epub");
  assert.equal(env.calls[3].cache, "no-store");
  assert.equal(statuses.length, 3);
  const done = statuses[2];
  assert.equal(done.state, "done");
  assert.equal(done.stage, "done");
  assert.equal(done.done, 2);
  assert.equal(done.total, 2);
  assert.equal(done.pages, 2);
  assert.equal(done.chapters, 3);
  assert.deepEqual(done.quality, { score: 88, tier: "T2", issues: [] });
  assert.equal(done.kindle, true);
  assert.equal(done.epub instanceof Blob, true);
  assert.equal(done.epub.size, 10);
  assert.equal(env.calls.some((call) => call.method === "DELETE"), false);
  assert.equal(env.clock.pending(), 0);
});

test("server engine maps upload errors from JSON and status codes", async () => {
  const jsonCase = makeServerEnv(async () =>
    jsonResponse(413, { error: "That file is larger than the 100 MB limit.", code: "too-large" })
  );
  const jsonStatuses = [];
  jsonCase.engine.start(bookFile(), "", (status) => jsonStatuses.push(status));
  await flush();
  assert.equal(jsonStatuses.length, 1);
  assert.equal(jsonStatuses[0].state, "error");
  assert.equal(jsonStatuses[0].code, "too-large");
  assert.equal(jsonStatuses[0].error, "That file is larger than the 100 MB limit.");

  const statusCase = makeServerEnv(async () => brokenJsonResponse(503));
  const statusStatuses = [];
  statusCase.engine.start(bookFile(), "", (status) => statusStatuses.push(status));
  await flush();
  assert.equal(statusStatuses.length, 1);
  assert.equal(statusStatuses[0].state, "error");
  assert.equal(statusStatuses[0].code, "busy");
  assert.equal(statusStatuses[0].error, "The converter is busy. Try again in a moment.");

  const networkCase = makeServerEnv(async () => {
    throw new TypeError("offline");
  });
  const networkStatuses = [];
  networkCase.engine.start(bookFile(), "", (status) => networkStatuses.push(status));
  await flush();
  assert.equal(networkStatuses.length, 1);
  assert.equal(networkStatuses[0].state, "error");
  assert.equal(networkStatuses[0].code, "network");
  assert.equal(networkStatuses[0].error, "");
});

test("server engine maps poll and EPUB errors", async () => {
  const poll404 = makeServerEnv(async (call) => {
    if (call.method === "POST") return jsonResponse(202, { id: "job-x", state: "queued" });
    if (call.url === "/api/jobs/job-x") return brokenJsonResponse(404);
    throw new Error("unexpected " + call.url);
  });
  const pollStatuses = [];
  poll404.engine.start(bookFile(), "", (status) => pollStatuses.push(status));
  await flush();
  await poll404.clock.tick(400);
  await flush();
  assert.equal(pollStatuses.at(-1).state, "error");
  assert.equal(pollStatuses.at(-1).code, "not-found");
  assert.equal(pollStatuses.at(-1).error, "No such conversion.");

  const epub500 = makeServerEnv(async (call) => {
    if (call.method === "POST") return jsonResponse(202, { id: "job-y", state: "queued" });
    if (call.url === "/api/jobs/job-y") {
      return jsonResponse(200, {
        id: "job-y",
        state: "done",
        stage: "done",
        done: 1,
        total: 1,
        pages: 1,
        chapters: 1,
        quality: {},
      });
    }
    if (call.url === "/api/jobs/job-y/epub") {
      return jsonResponse(500, { error: "The book is gone.", code: "internal" });
    }
    throw new Error("unexpected " + call.url);
  });
  const epubStatuses = [];
  epub500.engine.start(bookFile(), "", (status) => epubStatuses.push(status));
  await flush();
  await epub500.clock.tick(400);
  await flush();
  assert.equal(epubStatuses.at(-1).state, "error");
  assert.equal(epubStatuses.at(-1).code, "internal");
  assert.equal(epubStatuses.at(-1).error, "The book is gone.");
});

test("server engine cancel during upload discards the late job and ignores its status", async () => {
  const post = deferred();
  const env = makeServerEnv(async (call) => {
    if (call.url === "/api/jobs" && call.method === "POST") return post.promise;
    if (call.url === "/api/jobs/job-late" && call.method === "DELETE") {
      return { ok: true, status: 204, async json() { return {}; }, async blob() { return new Blob([]); } };
    }
    throw new Error("unexpected request " + call.method + " " + call.url);
  });

  const statuses = [];
  const handle = env.engine.start(bookFile(), "", (status) => statuses.push(status));
  await flush();
  assert.equal(env.calls.length, 1);

  handle.cancel();
  post.resolve(jsonResponse(202, { id: "job-late", state: "queued" }));
  await flush();

  assert.equal(statuses.length, 0);
  assert.equal(env.calls.length, 2);
  assert.equal(env.calls[1].method, "DELETE");
  assert.equal(env.calls[1].url, "/api/jobs/job-late");
  assert.equal(env.calls.some((call) => call.method === "GET"), false);
  assert.equal(env.clock.pending(), 0);
});

test("server engine cancel during a poll deletes the job and ignores the late response", async () => {
  const get = deferred();
  const env = makeServerEnv(async (call) => {
    if (call.url === "/api/jobs" && call.method === "POST") {
      return jsonResponse(202, { id: "job-2", state: "queued" });
    }
    if (call.url === "/api/jobs/job-2" && call.method === "GET") return get.promise;
    if (call.url === "/api/jobs/job-2" && call.method === "DELETE") {
      return { ok: true, status: 204, async json() { return {}; }, async blob() { return new Blob([]); } };
    }
    throw new Error("unexpected request " + call.method + " " + call.url);
  });

  const statuses = [];
  const handle = env.engine.start(bookFile(), "", (status) => statuses.push(status));
  await flush();
  await env.clock.tick(400);
  assert.equal(env.calls.filter((call) => call.method === "GET").length, 1);

  handle.cancel();
  get.resolve(
    jsonResponse(200, {
      id: "job-2",
      state: "done",
      stage: "done",
      done: 1,
      total: 1,
      pages: 1,
      chapters: 1,
      quality: {},
    })
  );
  await flush();

  assert.equal(statuses.length, 1);
  assert.equal(statuses[0].state, "queued");
  assert.equal(env.calls.some((call) => call.method === "DELETE" && call.url === "/api/jobs/job-2"), true);
  assert.equal(env.calls.some((call) => call.url.endsWith("/epub")), false);
  assert.equal(env.clock.pending(), 0);
});

test("server engine cancel during the EPUB download deletes the job and emits no done status", async () => {
  const epub = deferred();
  const env = makeServerEnv(async (call) => {
    if (call.url === "/api/jobs" && call.method === "POST") {
      return jsonResponse(202, { id: "job-3", state: "queued" });
    }
    if (call.url === "/api/jobs/job-3" && call.method === "GET") {
      return jsonResponse(200, {
        id: "job-3",
        state: "done",
        stage: "done",
        done: 1,
        total: 1,
        pages: 1,
        chapters: 1,
        quality: {},
      });
    }
    if (call.url === "/api/jobs/job-3/epub" && call.method === "GET") return epub.promise;
    if (call.url === "/api/jobs/job-3" && call.method === "DELETE") {
      return { ok: true, status: 204, async json() { return {}; }, async blob() { return new Blob([]); } };
    }
    throw new Error("unexpected request " + call.method + " " + call.url);
  });

  const statuses = [];
  const handle = env.engine.start(bookFile(), "", (status) => statuses.push(status));
  await flush();
  await env.clock.tick(400);
  await flush();
  assert.equal(env.calls.some((call) => call.url === "/api/jobs/job-3/epub"), true);

  handle.cancel();
  epub.resolve(blobResponse(200, new Blob(["epub"])));
  await flush();

  assert.equal(statuses.length, 1);
  assert.equal(statuses.some((status) => status.state === "done"), false);
  assert.equal(env.calls.some((call) => call.method === "DELETE" && call.url === "/api/jobs/job-3"), true);
});

test("server engine requests AZW3 and maps Kindle failures to reasons", async () => {
  let kindleMode = "ok";
  const env = makeServerEnv(async (call) => {
    if (call.url === "/api/jobs" && call.method === "POST") {
      return jsonResponse(202, { id: "job-k", state: "queued" });
    }
    if (call.url === "/api/jobs/job-k" && call.method === "GET") {
      return jsonResponse(200, {
        id: "job-k",
        state: "done",
        stage: "done",
        done: 1,
        total: 1,
        pages: 1,
        chapters: 1,
        quality: {},
        kindle: true,
      });
    }
    if (call.url === "/api/jobs/job-k/epub") {
      return blobResponse(200, new Blob(["epub"]));
    }
    if (call.url === "/api/jobs/job-k/azw3") {
      if (kindleMode === "ok") return blobResponse(200, new Blob(["azw3"]));
      if (kindleMode === "notFound") return jsonResponse(404, { code: "not-found" });
      if (kindleMode === "busy") return jsonResponse(503, { code: "busy" });
      if (kindleMode === "other") return jsonResponse(500, { code: "kindle-failed" });
      if (kindleMode === "unreachable") throw new TypeError("offline");
      if (kindleMode === "blobFail") {
        return {
          ok: true,
          status: 200,
          async json() {
            return {};
          },
          async blob() {
            throw new Error("read failed");
          },
        };
      }
    }
    throw new Error("unexpected request " + call.method + " " + call.url);
  });

  const statuses = [];
  const handle = env.engine.start(bookFile(), "", (status) => statuses.push(status));
  await flush();
  await env.clock.tick(400);
  await flush();
  assert.equal(statuses.at(-1).state, "done");
  assert.equal(statuses.at(-1).kindle, true);

  const azw3 = await env.engine.kindle(handle);
  assert.equal(azw3 instanceof Blob, true);
  assert.equal(azw3.size, 4);
  const azw3Calls = env.calls.filter((call) => call.url.endsWith("/azw3"));
  assert.equal(azw3Calls.length, 1);
  assert.equal(azw3Calls[0].cache, "no-store");

  const expectReason = async (mode, reason) => {
    kindleMode = mode;
    await assert.rejects(
      () => env.engine.kindle(handle),
      (error) => error.reason === reason
    );
  };
  await expectReason("notFound", "expired");
  await expectReason("busy", "busy");
  await expectReason("other", "other");
  await expectReason("unreachable", "unreachable");
  await expectReason("blobFail", "unreachable");
});


test("server engine password retry sends the entered password on the next upload", async () => {
  const postBodies = [];
  let posts = 0;
  const env = makeServerEnv(async (call) => {
    if (call.url === "/api/jobs" && call.method === "POST") {
      posts++;
      postBodies.push(call.body);
      if (posts === 1) return jsonResponse(202, { id: "job-p1", state: "queued" });
      return jsonResponse(202, { id: "job-p2", state: "queued" });
    }
    if (call.url === "/api/jobs/job-p1" && call.method === "GET") {
      return jsonResponse(200, {
        id: "job-p1",
        state: "error",
        code: "password",
        error: "This PDF is password-protected. Enter its password to continue.",
      });
    }
    if (call.url === "/api/jobs/job-p2" && call.method === "GET") {
      return jsonResponse(200, {
        id: "job-p2",
        state: "done",
        stage: "done",
        done: 2,
        total: 2,
        pages: 2,
        chapters: 1,
        quality: { score: 80, tier: "T2", issues: [] },
      });
    }
    if (call.url === "/api/jobs/job-p2/epub" && call.method === "GET") {
      return blobResponse(200, new Blob(["book"]));
    }
    throw new Error("unexpected request " + call.method + " " + call.url);
  });

  const firstStatuses = [];
  const handle1 = env.engine.start(bookFile("locked.pdf"), "", (status) => firstStatuses.push(status));
  await flush();
  await env.clock.tick(400);
  await flush();
  assert.equal(firstStatuses.at(-1).state, "error");
  assert.equal(firstStatuses.at(-1).code, "password");
  assert.equal(
    firstStatuses.at(-1).error,
    "This PDF is password-protected. Enter its password to continue."
  );
  assert.equal(postBodies[0].get("password"), null);
  assert.equal(env.calls.some((call) => call.method === "DELETE"), false);
  assert.equal(handle1.id, "job-p1");

  const secondStatuses = [];
  env.engine.start(bookFile("locked.pdf"), "hunter2", (status) => secondStatuses.push(status));
  await flush();
  assert.equal(postBodies.length, 2);
  assert.equal(postBodies[1].get("password"), "hunter2");
  assert.equal(postBodies[1].get("file").name, "locked.pdf");
  await env.clock.tick(400);
  await flush();

  assert.equal(env.calls.some((call) => call.method === "DELETE"), false);
  assert.equal(secondStatuses.at(-1).state, "done");
  assert.equal(secondStatuses.at(-1).pages, 2);
  assert.equal(secondStatuses.at(-1).epub.size, 4);
});

test("server engine cancel during the poll sleep deletes the job and sends no poll", async () => {
  const env = makeServerEnv(async (call) => {
    if (call.url === "/api/jobs" && call.method === "POST") {
      return jsonResponse(202, { id: "job-sleep", state: "queued" });
    }
    if (call.url === "/api/jobs/job-sleep" && call.method === "DELETE") {
      return { ok: true, status: 204, async json() { return {}; }, async blob() { return new Blob([]); } };
    }
    throw new Error("unexpected request " + call.method + " " + call.url);
  });

  const statuses = [];
  const handle = env.engine.start(bookFile(), "", (status) => statuses.push(status));
  await flush();
  assert.equal(statuses.length, 1);
  assert.equal(env.calls.filter((call) => call.method === "GET").length, 0);
  assert.equal(env.clock.pending(), 1);

  handle.cancel();
  await flush();
  assert.equal(env.calls.some((call) => call.method === "DELETE" && call.url === "/api/jobs/job-sleep"), true);
  assert.equal(statuses.length, 1);

  await env.clock.tick(400);
  await flush();
  assert.equal(env.calls.filter((call) => call.method === "GET").length, 0);
  assert.equal(statuses.length, 1);
  assert.equal(env.clock.pending(), 0);
});
