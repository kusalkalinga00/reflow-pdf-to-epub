"use strict";

// The browser engine: downloads and compiles the two WebAssembly modules,
// then converts each file in a fresh module worker and reports the same
// status objects the server's job endpoint returns.
(function () {
  const MAX_BYTES = 100 * 1024 * 1024;
  const MODULE_FILES = { app: "app.wasm", pdfium: "pdfium.wasm" };
  const MODULE_STALL_MS = 5000;
  const MODULE_ATTEMPTS = 3;

  const STOPPED_MESSAGE = "The converter stopped unexpectedly.";
  const PASSWORD_PROMPT = "This PDF is password-protected. Enter its password to continue.";
  const PASSWORD_WRONG = "That password did not open the PDF.";

  const copy = {
    idleNote:
      "Or drop it anywhere on this page. Up to 100 MB and 1,000 pages. Very large books can run out of memory.",
    footer: "Converted in your browser. Your PDF is never uploaded.",
    uploadHeading: "Opening the file…",
    uploadStep: "Open",
    openingHeading: "Opening the file…",
    waitHeading: "Loading the converter…",
    waitNote: "About 8 MB on your first visit. Your PDF stays on your device.",
    waitAnnounce: "Loading the converter.",
    workingNote: "Keep this tab open. Large books take longer, especially on phones.",
    failed: {
      load: {
        heading: "The converter didn’t download",
        hint: "Check your connection, then try again. Your PDF was not uploaded.",
        retry: true,
      },
      unsupported: {
        heading: "This browser can’t run the converter",
        hint: "Update your browser, or open this page in a current version of Chrome, Edge, Firefox or Safari.",
        retry: false,
        hideFile: true,
        hideChoose: true,
        hideActions: true,
      },
      internal: {
        heading: "The conversion stopped",
        hint: "This device may have run out of memory. Close other tabs and try again, split the PDF, or use a computer.",
        retry: true,
      },
      "too-large": {
        heading: "This PDF is larger than the 100 MB limit",
        hint: "Split the PDF into parts and convert them one at a time.",
        retry: false,
      },
      "no-text": {
        heading: "Nothing to put in a book",
        hint: "There are no words or images in this file to build a book from.",
        retry: false,
      },
      "invalid-output": {
        heading: "The book didn’t pass our checks",
        hint: "No EPUB was saved. Try another PDF.",
        retry: false,
      },
    },
    unknownFailure: {
      heading: "The conversion stopped",
      hint: "This device may have run out of memory. Close other tabs and try again, split the PDF, or use a computer.",
      retry: true,
    },
    failedHints: {
      "too-many-pages": "Split the PDF into parts and convert them one at a time.",
      invalid: "Choose a file that ends in .pdf and opens in a PDF reader.",
    },
    fallbackHint: "This device may have run out of memory. Close other tabs and try again, split the PDF, or use a computer.",
    failedFallbackHeading: "The conversion stopped",
    passwordPrompt: PASSWORD_PROMPT,
    knownCodes: [
      "password",
      "too-large",
      "too-many-pages",
      "invalid",
      "no-text",
      "invalid-output",
      "internal",
      "load",
      "unsupported",
    ],
    retryCodes: ["load", "internal"],
    retryUnknown: false,
  };

  const WORKER_CODES = new Set([
    "password",
    "too-large",
    "too-many-pages",
    "invalid",
    "no-text",
    "invalid-output",
    "internal",
  ]);

  const SAFE_MESSAGES = {
    "too-large": "This PDF is larger than the 100 MB limit",
    "too-many-pages": "This PDF has more than the 1000 page limit.",
    invalid: "This file is not a readable PDF.",
    "no-text": "This PDF has no extractable text. It looks like a scan, and OCR is not available yet.",
    "invalid-output": "The book didn’t pass our checks",
    internal: STOPPED_MESSAGE,
    load: "The converter didn’t download",
    unsupported: "This browser can’t run the converter",
  };

  const wasmSupported =
    typeof globalThis.WebAssembly === "object" &&
    globalThis.WebAssembly !== null &&
    typeof globalThis.WebAssembly.compile === "function";

  // Probe whether the Worker constructor reads the {type} option. The getter
  // aborts construction, so a modern engine loads nothing; older engines that
  // ignore the options dictionary do construct a worker, which is terminated.
  function moduleWorkersSupported() {
    if (typeof globalThis.Worker !== "function") return false;
    let seen = false;
    let probe = null;
    try {
      probe = new globalThis.Worker("worker.js", {
        get type() {
          seen = true;
          throw new Error("probe");
        },
      });
    } catch {
      /* the getter stopped construction */
    }
    if (probe && typeof probe.terminate === "function") {
      try {
        probe.terminate();
      } catch {
        /* already gone */
      }
    }
    return seen;
  }

  const supported = wasmSupported && moduleWorkersSupported();

  const moduleLoads = new Map();
  let loadedModules = null;

  // A stalled download gets up to two more attempts 5 s apart; the first ok
  // response wins and the other attempts are aborted.
  function fetchModule(url) {
    return new Promise((resolve, reject) => {
      const attempts = [];
      let timer = null;
      let settled = false;

      function clearTimer() {
        if (timer !== null) {
          globalThis.clearTimeout(timer);
          timer = null;
        }
      }

      function abortOthers(winner) {
        for (const attempt of attempts) {
          if (attempt === winner) continue;
          try {
            attempt.controller.abort();
          } catch {
            /* already gone */
          }
        }
      }

      function failAll() {
        if (settled) return;
        if (attempts.length === 0 || !attempts.every((attempt) => attempt.failed)) return;
        settled = true;
        clearTimer();
        reject(new Error("module load failed"));
      }

      function scheduleNext() {
        clearTimer();
        if (settled || attempts.length >= MODULE_ATTEMPTS) return;
        timer = globalThis.setTimeout(() => {
          timer = null;
          if (settled || attempts.length >= MODULE_ATTEMPTS) return;
          startAttempt();
        }, MODULE_STALL_MS);
      }

      function startAttempt() {
        if (settled) return;
        const controller = new globalThis.AbortController();
        const attempt = { controller, failed: false };
        attempts.push(attempt);
        if (attempts.length < MODULE_ATTEMPTS) scheduleNext();
        else clearTimer();
        const init = { signal: controller.signal };
        // Browsers make a second cacheable request for the same URL wait for
        // the first, which would defeat the retry.
        if (attempts.length > 1) init.cache = "no-store";
        let request;
        try {
          request = globalThis.fetch(url, init);
        } catch (error) {
          request = Promise.reject(error);
        }
        Promise.resolve(request).then(
          (response) => {
            if (settled) return;
            if (response && response.ok) {
              settled = true;
              clearTimer();
              abortOthers(attempt);
              resolve(response);
              return;
            }
            attempt.failed = true;
            failAll();
          },
          () => {
            if (settled) return;
            attempt.failed = true;
            failAll();
          }
        );
      }

      startAttempt();
    });
  }

  function loadModule(name) {
    let pending = moduleLoads.get(name);
    if (pending) return pending;
    pending = (async () => {
      const url = new globalThis.URL(name, globalThis.document.baseURI).href;
      const response = await fetchModule(url);
      if (!response || !response.ok) throw new Error("module load failed");
      const bytes = await response.arrayBuffer();
      return await globalThis.WebAssembly.compile(bytes);
    })();
    moduleLoads.set(name, pending);
    pending.catch(() => {
      if (moduleLoads.get(name) === pending) moduleLoads.delete(name);
    });
    return pending;
  }

  function loadModules() {
    if (loadedModules) return Promise.resolve(loadedModules);
    return Promise.all([loadModule(MODULE_FILES.app), loadModule(MODULE_FILES.pdfium)]).then(([app, pdfium]) => {
      loadedModules = { app, pdfium };
      return loadedModules;
    });
  }

  function workerError(data, passwordSent) {
    const rawCode = typeof data.code === "string" ? data.code : "";
    const code = WORKER_CODES.has(rawCode) ? rawCode : "internal";
    if (code === "password") {
      return { code, message: passwordSent ? PASSWORD_WRONG : PASSWORD_PROMPT };
    }
    return { code, message: SAFE_MESSAGES[code] };
  }

  function start(file, password, onStatus) {
    let canceled = false;
    let settled = false;
    let worker = null;
    let workerSpoke = false;

    function terminate() {
      if (!worker) return;
      const current = worker;
      worker = null;
      try {
        current.terminate();
      } catch {
        /* already gone */
      }
    }

    function emit(status) {
      if (canceled || settled) return;
      onStatus(status);
    }

    function terminal(status) {
      if (canceled || settled) return;
      settled = true;
      terminate();
      onStatus(status);
    }

    function crash() {
      terminal({ state: "error", code: "internal", error: STOPPED_MESSAGE, kindle: false });
    }

    function workerFailure() {
      if (canceled || settled) return;
      if (!workerSpoke) {
        terminal({ state: "error", code: "load", error: SAFE_MESSAGES.load, kindle: false });
        return;
      }
      crash();
    }

    function attach(current) {
      current.onmessage = (event) => {
        if (canceled || settled) return;
        workerSpoke = true;
        const data = event && event.data;
        if (!data || typeof data !== "object") return;
        if (data.type === "ready") return;

        if (data.type === "progress") {
          const total = Number(data.total) || 0;
          emit({
            state: "running",
            stage: typeof data.stage === "string" ? data.stage : "",
            done: Number(data.done) || 0,
            total,
            pages: total,
            kindle: false,
          });
          return;
        }

        if (data.type === "done") {
          const pages = Number(data.pages) || 0;
          let blob;
          try {
            blob = new globalThis.Blob([data.epub], { type: "application/epub+zip" });
          } catch {
            crash();
            return;
          }
          terminal({
            state: "done",
            stage: "done",
            done: pages,
            total: pages,
            pages,
            chapters: Number(data.chapters) || 0,
            quality: data.quality && typeof data.quality === "object" ? data.quality : {},
            kindle: false,
            epub: blob,
          });
          return;
        }

        if (data.type === "error") {
          const failure = workerError(data, Boolean(password));
          terminal({ state: "error", code: failure.code, error: failure.message, kindle: false });
        }
      };

      current.onerror = (event) => {
        if (event && typeof event.preventDefault === "function") event.preventDefault();
        workerFailure();
      };

      current.onmessageerror = () => {
        workerFailure();
      };
    }

    const handle = {
      waiting: supported && !loadedModules && (!file || file.size <= MAX_BYTES),
      cancel() {
        if (canceled) return;
        canceled = true;
        if (settled) return;
        settled = true;
        terminate();
      },
    };

    async function run() {
      if (canceled) return;
      if (!supported) {
        terminal({ state: "error", code: "unsupported", error: SAFE_MESSAGES.unsupported, kindle: false });
        return;
      }
      if (!file || file.size > MAX_BYTES) {
        terminal({ state: "error", code: "too-large", error: SAFE_MESSAGES["too-large"], kindle: false });
        return;
      }

      let modules;
      try {
        modules = await loadModules();
      } catch {
        if (canceled) return;
        terminal({ state: "error", code: "load", error: SAFE_MESSAGES.load, kindle: false });
        return;
      }
      if (canceled) return;

      let buffer;
      try {
        buffer = await file.arrayBuffer();
      } catch {
        if (canceled) return;
        terminal({ state: "error", code: "internal", error: STOPPED_MESSAGE, kindle: false });
        return;
      }
      if (canceled) return;

      let current;
      try {
        current = new globalThis.Worker(new globalThis.URL("worker.js", globalThis.document.baseURI), {
          type: "module",
        });
      } catch {
        if (canceled) return;
        terminal({ state: "error", code: "unsupported", error: SAFE_MESSAGES.unsupported, kindle: false });
        return;
      }
      if (canceled) {
        try {
          current.terminate();
        } catch {
          /* never started */
        }
        return;
      }

      worker = current;
      attach(current);
      emit({ state: "running", stage: "", done: 0, total: 0, pages: 0, kindle: false });
      try {
        current.postMessage(
          {
            type: "convert",
            name: file.name,
            password: password || "",
            pdf: buffer,
            modules: { app: modules.app, pdfium: modules.pdfium },
          },
          [buffer]
        );
      } catch {
        if (!canceled) {
          terminal({ state: "error", code: "unsupported", error: SAFE_MESSAGES.unsupported, kindle: false });
        }
      }
    }

    run().catch(() => {
      if (!canceled) crash();
    });

    return handle;
  }

  globalThis.ReflowEngine = {
    supported,
    copy,
    start,
  };

  if (supported) {
    loadModules().catch(() => {
      /* a later file choice retries the download */
    });
  }
})();
