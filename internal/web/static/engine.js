"use strict";

// The server engine: uploads to /api/jobs, polls the job, downloads the EPUB
// and asks the server for the Kindle file. app.js drives the page through the
// copy and the start/kindle methods defined here.
(function () {
  const copy = {
    idleNote: "Or drop it anywhere on this page. Up to 100 MB and 1,000 pages.",
    footer: "Converted in memory. Nothing is saved.",
    uploadHeading: "Uploading…",
    uploadStep: "Upload",
    openingHeading: "Opening the PDF…",
    queuedHeading: "Waiting for a free converter…",
    queuedAnnounce: "Waiting for a free converter.",
    workingNote: "",
    failedHeadings: {
      network: "Reflow is not responding",
      "not-found": "This conversion has expired",
    },
    failedHints: {
      "too-large": "Split the PDF into parts, or start Reflow with a higher -max-mb.",
      "too-many-pages": "Split the PDF into parts and convert them one at a time.",
      invalid: "Choose a file that ends in .pdf and opens in a PDF reader.",
      "no-text": "There are no words or images in this file to build a book from.",
      busy: "Other books are converting. Wait a moment and try again.",
      timeout: "Try a smaller part of the PDF.",
      network: "Check that the server is still running, then try again.",
      "not-found": "Convert the PDF again.",
    },
    fallbackHint: "Try again. If it keeps failing, the PDF may be damaged.",
    failedFallbackHeading: "Conversion failed",
    passwordPrompt: "This PDF is password-protected. Enter its password to continue.",
    knownCodes: [
      "password",
      "password-too-long",
      "too-large",
      "too-many-pages",
      "invalid",
      "no-text",
      "timeout",
      "internal",
      "busy",
      "not-found",
      "not-ready",
      "upload",
      "no-file",
      "method",
      "network",
      "kindle-unavailable",
      "kindle-failed",
    ],
    retryCodes: [
      "busy",
      "timeout",
      "internal",
      "network",
      "not-found",
      "not-ready",
      "no-file",
      "upload",
    ],
    retryUnknown: true,
    kindleNotes: {
      idle: "AZW3 is for copying to a Kindle over USB. For Send to Kindle, use the EPUB.",
      preparing: "Preparing the Kindle file. Large books take longer.",
      saved: "Kindle file saved. Copy it to your Kindle over USB.",
      expired: "This conversion has expired. Convert the PDF again to get the Kindle file.",
    },
    kindleFailedNotes: {
      unreachable: "Reflow is not responding. Check that the server is still running, then try again.",
      busy: "Other books are converting. Wait a moment and try again.",
      other: "Couldn’t make the Kindle file. Try again.",
    },
    kindleAnnounce: {
      preparing: "Preparing the Kindle file.",
      saved: "Kindle file saved.",
    },
  };

  function sleep(ms) {
    return new Promise((resolve) => globalThis.setTimeout(resolve, ms));
  }

  async function readError(response) {
    let message = "";
    let code = "";
    try {
      const body = await response.json();
      if (body && typeof body === "object") {
        if (typeof body.error === "string") message = body.error;
        if (typeof body.code === "string") code = body.code;
      }
    } catch {
      /* not JSON; fall back to the status code */
    }
    if (!code) {
      if (response.status === 413) code = "too-large";
      else if (response.status === 503) code = "busy";
      else if (response.status === 404) code = "not-found";
      else if (response.status === 409) code = "not-ready";
      else if (response.status >= 500) code = "internal";
    }
    if (!message) {
      if (code === "too-large") message = "That file is too large.";
      else if (code === "too-many-pages") message = "This PDF has more pages than the limit.";
      else if (code === "invalid") message = "This file is not a readable PDF.";
      else if (code === "no-text") message = "This PDF has no extractable text.";
      else if (code === "timeout") message = "The conversion timed out.";
      else if (code === "busy") message = "The converter is busy. Try again in a moment.";
      else if (code === "not-found") message = "No such conversion.";
      else if (code === "not-ready") message = "That conversion is not finished yet.";
      else if (code === "password") message = "This PDF is password-protected. Enter its password to continue.";
      else if (code === "password-too-long") message = "That password is too long.";
      else message = "Conversion failed.";
    }
    return { code, message };
  }

  function deleteJob(id) {
    if (!id) return;
    globalThis.fetch("/api/jobs/" + encodeURIComponent(id), { method: "DELETE" }).catch(() => {
      /* the job expires on its own */
    });
  }

  async function discardJobResponse(response) {
    if (!response || !response.ok) return;
    try {
      const body = await response.json();
      if (body && body.id) deleteJob(body.id);
    } catch {
      /* no job id to clean up */
    }
  }

  async function readKindleError(response) {
    let code = "";
    try {
      const body = await response.json();
      if (body && typeof body === "object" && typeof body.code === "string") {
        code = body.code;
      }
    } catch {
      /* not JSON; the status still distinguishes busy */
    }
    return code;
  }

  function kindleError(reason) {
    const error = new Error(reason);
    error.reason = reason;
    return error;
  }

  async function requestKindle(handle) {
    const id = handle && handle.id;
    if (!id) throw kindleError("other");

    let response;
    try {
      response = await globalThis.fetch("/api/jobs/" + encodeURIComponent(id) + "/azw3", { cache: "no-store" });
    } catch {
      throw kindleError("unreachable");
    }

    if (!response.ok) {
      const code = await readKindleError(response);
      if (code === "not-found") throw kindleError("expired");
      if (response.status === 503) throw kindleError("busy");
      throw kindleError("other");
    }

    try {
      return await response.blob();
    } catch {
      throw kindleError("unreachable");
    }
  }

  function start(file, password, onStatus) {
    let canceled = false;
    let settled = false;
    const handle = {
      id: null,
      waiting: false,
      cancel() {
        if (canceled || settled) return;
        canceled = true;
        const id = handle.id;
        handle.id = null;
        if (id) deleteJob(id);
      },
    };

    function emit(status) {
      if (canceled || settled) return;
      if (status.state === "error" || status.state === "done" || status.state === "canceled") {
        settled = true;
      }
      onStatus(status);
    }

    async function finish(status) {
      const id = status.id || handle.id;
      let response;
      try {
        response = await globalThis.fetch("/api/jobs/" + encodeURIComponent(id) + "/epub", { cache: "no-store" });
      } catch {
        emit({ state: "error", code: "network", error: "" });
        return;
      }
      if (canceled) return;
      if (!response.ok) {
        const error = await readError(response);
        if (canceled) return;
        emit({ state: "error", code: error.code, error: error.message });
        return;
      }
      let blob;
      try {
        blob = await response.blob();
      } catch {
        emit({ state: "error", code: "network", error: "" });
        return;
      }
      if (canceled) return;
      emit({ ...status, epub: blob });
    }

    async function poll(first) {
      let status = first;
      for (;;) {
        if (canceled || settled) return;
        if (status.state === "error") {
          emit({
            ...status,
            state: "error",
            code: status.code || "",
            error: status.error || "Conversion failed.",
          });
          return;
        }
        if (status.state === "canceled") {
          emit({ ...status, state: "canceled" });
          return;
        }
        if (status.state === "done") {
          await finish(status);
          return;
        }
        emit(status);

        await sleep(400);
        if (canceled || settled) return;

        let response;
        try {
          response = await globalThis.fetch("/api/jobs/" + encodeURIComponent(handle.id), { cache: "no-store" });
        } catch {
          emit({ state: "error", code: "network", error: "" });
          return;
        }
        if (canceled) return;
        if (!response.ok) {
          const error = await readError(response);
          if (canceled) return;
          emit({ state: "error", code: error.code, error: error.message });
          return;
        }
        try {
          status = await response.json();
        } catch {
          emit({ state: "error", code: "internal", error: "Conversion failed." });
          return;
        }
      }
    }

    async function run() {
      const body = new globalThis.FormData();
      body.append("file", file);
      if (password) body.append("password", password);

      let response;
      try {
        response = await globalThis.fetch("/api/jobs", { method: "POST", body });
      } catch {
        emit({ state: "error", code: "network", error: "" });
        return;
      }
      if (canceled) {
        await discardJobResponse(response);
        return;
      }
      if (!response.ok) {
        const error = await readError(response);
        if (canceled) return;
        emit({ state: "error", code: error.code, error: error.message });
        return;
      }

      let status;
      try {
        status = await response.json();
      } catch {
        if (canceled) return;
        emit({ state: "error", code: "internal", error: "Conversion failed." });
        return;
      }
      if (canceled) {
        if (status && status.id) deleteJob(status.id);
        return;
      }
      if (!status || !status.id) {
        emit({ state: "error", code: "internal", error: "Conversion failed." });
        return;
      }
      handle.id = status.id;
      await poll(status);
    }

    run().catch(() => {
      emit({ state: "error", code: "internal", error: "Conversion failed." });
    });

    return handle;
  }

  globalThis.ReflowEngine = {
    supported: true,
    copy,
    start,
    kindle: requestKindle,
  };
})();
