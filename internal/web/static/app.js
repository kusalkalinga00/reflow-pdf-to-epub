"use strict";

const engine = globalThis.ReflowEngine;
const copy = engine.copy;

const stage = document.getElementById("stage");
const views = {
  idle: document.getElementById("view-idle"),
  working: document.getElementById("view-working"),
  password: document.getElementById("view-password"),
  failed: document.getElementById("view-failed"),
  result: document.getElementById("view-result"),
};
const live = document.getElementById("status");
const fileInput = document.getElementById("file");

const idleNote = document.querySelector("#view-idle .note");
const footerNote = document.querySelector(".foot p");

const workingFile = document.getElementById("working-file");
const workingSize = document.getElementById("working-size");
const workingTitle = document.getElementById("working-title");
const stepsList = document.getElementById("steps");
const stepEls = Array.from(stepsList.children);
const elapsed = document.getElementById("elapsed");
const workingNote = document.getElementById("working-note");
const cancelButton = document.getElementById("cancel");
const workingArt = document.getElementById("working-art");
const workingMap = document.getElementById("working-map");
const pagemap = document.getElementById("pagemap");
const progress = document.getElementById("progress");

const passwordFile = document.getElementById("password-file");
const passwordSize = document.getElementById("password-size");
const passwordForm = document.getElementById("password-form");
const passwordInput = document.getElementById("password");
const passwordMessage = document.getElementById("password-message");

const failedFile = document.getElementById("failed-file");
const failedFileLine = failedFile.closest(".file");
const failedSize = document.getElementById("failed-size");
const failedTitle = document.getElementById("failed-title");
const failedHint = document.getElementById("failed-hint");
const failedActions = views.failed.querySelector(".actions");
const failedChoose = views.failed.querySelector("[data-choose]");
const retryButton = document.getElementById("retry");

const resultFile = document.getElementById("result-file");
const resultSize = document.getElementById("result-size");
const facts = document.getElementById("facts");
const download = document.getElementById("download");
const kindleButton = document.getElementById("kindle");
const kindleNote = document.getElementById("kindle-note");
const kindleLabel = document.getElementById("kindle-label");
const kindleBusy = document.getElementById("kindle-busy");
const scoreEl = document.getElementById("score");
const tierEl = document.getElementById("tier");
const warningsList = document.getElementById("warnings");
const carriedSection = document.getElementById("carried");
const carriedList = document.getElementById("carried-list");

let firstView = true;
let currentFile = null;
let currentPassword = "";
let runAttemptedPassword = false;
let runToken = 0;
let runActive = false;
let activeRun = null;
let resultHandle = null;
let runWaiting = false;
let objectURL = null;
let kindleBlob = null;
let kindleSeq = 0;

let runStartedAt = 0;
let clockTimer = 0;
let runStep = 0;
let runPhase = "opening";
let runHeading = "";
let lastAnnouncedPhase = "";
let mapTotal = 0;
let mapFilled = 0;
let mapCells = [];
let mapRestartedForRendering = false;
let dragDepth = 0;

const STEP_BY_STAGE = {
  "": 1,
  "reading": 1,
  "rendering": 1,
  "laying out": 2,
  "writing": 3,
  "validating": 3,
};

function applyCopy() {
  if (idleNote) idleNote.textContent = copy.idleNote;
  if (footerNote) footerNote.textContent = copy.footer;
  if (copy.uploadStep) stepEls[0].textContent = copy.uploadStep;
  if (copy.uploadHeading) workingTitle.textContent = copy.uploadHeading;
  workingNote.hidden = true;
}

// One place switches the single stage; the new view's heading takes focus
// unless we are still on the initial load or the view has its own input.
function showView(name) {
  for (const [key, view] of Object.entries(views)) {
    view.hidden = key !== name;
  }
  stage.dataset.view = name;
  if (firstView) {
    firstView = false;
    return;
  }
  if (name === "password") {
    passwordInput.focus();
    return;
  }
  const heading = views[name].querySelector("h1, h2");
  if (heading) heading.focus();
}

function announce(message) {
  if (!message) return;
  // A changed node wakes a live region even when the words repeat.
  if (live.textContent === message) live.textContent = "";
  live.textContent = message;
}

function announceStage(key, message) {
  if (!message || key === lastAnnouncedPhase) return;
  lastAnnouncedPhase = key;
  announce(message);
}

function formatSize(bytes) {
  if (bytes < 1024) return bytes + " B";
  if (bytes < 1024 * 1024) return Math.round(bytes / 1024) + " KB";
  const mb = bytes / (1024 * 1024);
  return (mb >= 100 ? mb.toFixed(0) : mb.toFixed(1)) + " MB";
}

function epubName(name) {
  return name.replace(/\.pdf$/i, "") + ".epub";
}

function kindleName(name) {
  return epubName(name).replace(/\.epub$/i, ".azw3");
}

function setKindleState(state, reason) {
  const notes = copy.kindleNotes || {};
  const failedNotes = copy.kindleFailedNotes || {};
  const announces = copy.kindleAnnounce || {};
  kindleButton.dataset.state = state;
  let note = notes[state] || "";
  let error = false;
  if (state === "failed") {
    note = failedNotes[reason] || failedNotes.other || "";
    error = true;
  } else if (state === "expired") {
    error = true;
  }
  kindleNote.textContent = note;
  kindleNote.classList.toggle("is-error", error);

  const preparing = state === "preparing";
  if (preparing || state === "expired") {
    kindleButton.setAttribute("aria-disabled", "true");
  } else {
    kindleButton.removeAttribute("aria-disabled");
  }
  kindleLabel.classList.toggle("is-off", preparing);
  kindleBusy.classList.toggle("is-off", !preparing);
  // The span that is not showing stays out of the accessible name.
  if (preparing) {
    kindleLabel.setAttribute("aria-hidden", "true");
    kindleBusy.removeAttribute("aria-hidden");
  } else {
    kindleLabel.removeAttribute("aria-hidden");
    kindleBusy.setAttribute("aria-hidden", "true");
  }

  if (state === "preparing" || state === "saved") {
    announce(announces[state]);
  } else if (state === "failed" || state === "expired") {
    announce(note);
  }
}

function resetKindle() {
  kindleSeq++;
  kindleBlob = null;
  setKindleState("idle");
}

function saveKindleFile(blob) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = kindleName(currentFile ? currentFile.name : "book.pdf");
  link.hidden = true;
  document.body.appendChild(link);
  link.click();
  link.remove();
  // Safari can cancel the save if its object URL is revoked too soon.
  window.setTimeout(() => URL.revokeObjectURL(url), 60000);
}

function requestKindle() {
  if (!resultHandle || typeof engine.kindle !== "function") return;
  const seq = ++kindleSeq;
  setKindleState("preparing");

  engine.kindle(resultHandle).then(
    (blob) => {
      if (seq !== kindleSeq) return;
      kindleBlob = blob;
      setKindleState("saved");
      saveKindleFile(blob);
    },
    (error) => {
      if (seq !== kindleSeq) return;
      const reason = error && error.reason ? error.reason : "other";
      setKindleState("failed", reason);
    }
  );
}

function isPDF(file) {
  return file.type === "application/pdf" || /\.pdf$/i.test(file.name);
}

function formatElapsed(ms) {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  const minutes = Math.floor(seconds / 60);
  return minutes + ":" + String(seconds % 60).padStart(2, "0");
}

function startClock(token) {
  stopClock();
  runStartedAt = Date.now();
  elapsed.textContent = "0:00 elapsed";
  clockTimer = window.setInterval(() => {
    if (token !== runToken || !runActive) return;
    elapsed.textContent = formatElapsed(Date.now() - runStartedAt) + " elapsed";
  }, 1000);
}

function stopClock() {
  if (clockTimer) {
    window.clearInterval(clockTimer);
    clockTimer = 0;
  }
}

function applySteps() {
  stepEls.forEach((item, index) => {
    item.classList.toggle("is-done", index < runStep);
    item.classList.toggle("is-now", index === runStep);
    if (index === runStep) item.setAttribute("aria-current", "step");
    else item.removeAttribute("aria-current");
  });
}

function resetSteps() {
  runStep = 0;
  applySteps();
}

function advanceStep(index) {
  if (index <= runStep) return;
  runStep = index;
  applySteps();
}

function setWorkingHeading(text) {
  if (runHeading === text) return;
  runHeading = text;
  workingTitle.textContent = text;
}

function setWorkingNote(text) {
  if (!text) {
    workingNote.textContent = "";
    workingNote.hidden = true;
    return;
  }
  workingNote.textContent = text;
  workingNote.hidden = false;
}

function setTitleForHeading(heading) {
  const name = currentFile ? currentFile.name : "book.pdf";
  document.title = heading + " · " + name;
}

function clearMap() {
  mapCells = [];
  mapTotal = 0;
  mapFilled = 0;
  pagemap.replaceChildren();
  workingArt.hidden = false;
  workingMap.hidden = true;
  progress.max = 1;
  progress.removeAttribute("value");
}

function buildMap(total) {
  mapCells = new Array(total);
  pagemap.replaceChildren();
  // Short documents get larger pages, so the map never looks lost.
  pagemap.classList.toggle("is-few", total <= 12);
  pagemap.classList.toggle("is-some", total > 12 && total <= 60);
  pagemap.classList.toggle("is-dense", total > 400);
  const fragment = document.createDocumentFragment();
  for (let i = 0; i < total; i++) {
    const cell = document.createElement("i");
    mapCells[i] = cell;
    fragment.appendChild(cell);
  }
  pagemap.appendChild(fragment);
  mapTotal = total;
  mapFilled = 0;
  workingArt.hidden = true;
  workingMap.hidden = false;
  progress.max = total;
  progress.value = 0;
}

function ensureMap(total) {
  if (total <= 0) return;
  if (mapTotal !== total || mapCells.length !== total) {
    buildMap(total);
    return;
  }
  workingArt.hidden = true;
  workingMap.hidden = false;
}

function setMapFilled(count) {
  if (mapCells.length === 0) return;
  const target = Math.max(0, Math.min(count, mapCells.length));
  if (target > mapFilled) {
    for (let i = mapFilled; i < target; i++) mapCells[i].classList.add("is-read");
  } else if (target < mapFilled) {
    for (let i = target; i < mapFilled; i++) mapCells[i].classList.remove("is-read");
  }
  mapFilled = target;
  progress.value = mapFilled;
}

function resetRun() {
  stopClock();
  resetSteps();
  clearMap();
  runPhase = "opening";
  runWaiting = false;
  runHeading = "";
  setWorkingHeading(copy.uploadHeading);
  setWorkingNote("");
  lastAnnouncedPhase = "";
  mapRestartedForRendering = false;
  elapsed.textContent = "0:00 elapsed";
}

function showWaiting() {
  runWaiting = true;
  clearMap();
  setWorkingHeading(copy.waitHeading);
  setTitleForHeading(copy.waitHeading);
  setWorkingNote(copy.waitNote);
  announceStage("waiting", copy.waitAnnounce);
}

function beginConverting() {
  if (!runWaiting) return;
  runWaiting = false;
  setWorkingNote(copy.workingNote);
}

function releaseResult() {
  if (objectURL) {
    URL.revokeObjectURL(objectURL);
    objectURL = null;
  }
  download.removeAttribute("href");
  download.removeAttribute("download");
  resultHandle = null;
  resetKindle();
}

function openPicker() {
  if (!engine.supported || runActive) return;
  fileInput.value = "";
  fileInput.click();
}

document.querySelectorAll("[data-choose]").forEach((button) => {
  button.addEventListener("click", openPicker);
});

fileInput.addEventListener("change", () => {
  const file = fileInput.files && fileInput.files[0];
  fileInput.value = "";
  if (file) handleChosenFile(file);
});

function handleChosenFile(file) {
  if (!engine.supported || !file || runActive) return;
  if (!isPDF(file)) {
    runToken++;
    stopClock();
    runActive = false;
    activeRun = null;
    currentFile = file;
    currentPassword = "";
    runAttemptedPassword = false;
    releaseResult();
    showFailed("invalid", "That is not a PDF");
    return;
  }
  startConversion(file, "", false);
}

function startConversion(file, password, fromPassword) {
  const token = ++runToken;
  runActive = true;
  currentFile = file;
  currentPassword = password || "";
  runAttemptedPassword = fromPassword || currentPassword !== "";
  releaseResult();
  resetRun();

  workingFile.textContent = file.name;
  workingSize.textContent = formatSize(file.size);
  showView("working");
  document.title = copy.uploadHeading + " · " + file.name;
  announce("Conversion started.");
  startClock(token);

  const handle = engine.start(file, currentPassword, (status) => {
    if (token !== runToken) return;
    handleStatus(token, status);
  });
  if (token !== runToken || !runActive) return;
  activeRun = handle;
  if (handle && handle.waiting && copy.waitHeading) {
    showWaiting();
  } else {
    setWorkingNote(copy.workingNote);
  }
}

function handleStatus(token, status) {
  if (token !== runToken || !status) return;
  if (status.state === "error") {
    failRun(token, { code: status.code || "", message: status.error || "" });
    return;
  }
  if (status.state === "canceled") {
    cancelFromRun(token);
    return;
  }
  if (status.state === "done") {
    finishRun(token, status);
    return;
  }
  renderWorkingStatus(status);
}

function renderWorkingStatus(status) {
  if (status.state === "queued") {
    setWorkingHeading(copy.queuedHeading);
    setTitleForHeading(copy.queuedHeading);
    announceStage("queued", copy.queuedAnnounce);
    return;
  }
  if (status.state !== "running") return;
  beginConverting();

  const rawStage = typeof status.stage === "string" ? status.stage : "";
  const phase = rawStage === "" ? "opening" : rawStage;
  if (phase !== runPhase) {
    if (phase === "rendering" && !mapRestartedForRendering) {
      mapRestartedForRendering = true;
      setMapFilled(0);
    }
    runPhase = phase;
  }

  const total = Number(status.total) || 0;
  const done = Number(status.done) || 0;
  if (total > 0) ensureMap(total);
  if ((rawStage === "reading" || rawStage === "rendering") && total > 0) {
    setMapFilled(Math.max(mapFilled, Math.min(done, total)));
  }

  const step = STEP_BY_STAGE[rawStage];
  if (typeof step === "number") advanceStep(step);

  if (rawStage === "done") {
    // The status can report done before state becomes done; keep what is shown.
    return;
  }

  let heading = runHeading || copy.openingHeading;
  let hasPageCount = false;
  if (rawStage === "") {
    heading = copy.openingHeading;
  } else if (rawStage === "reading") {
    if (total > 0) {
      heading = "Reading page " + mapFilled + " of " + total;
      hasPageCount = true;
    } else {
      heading = copy.openingHeading;
    }
  } else if (rawStage === "laying out") {
    heading = "Laying out the book…";
  } else if (rawStage === "rendering") {
    if (total > 0) {
      heading = "Rendering page " + mapFilled + " of " + total;
      hasPageCount = true;
    } else {
      heading = "Rendering pages…";
    }
  } else if (rawStage === "writing") {
    heading = "Writing the EPUB…";
  } else if (rawStage === "validating") {
    heading = "Checking the EPUB…";
  }

  setWorkingHeading(heading);
  if (hasPageCount) {
    const percent = Math.min(100, Math.floor((100 * mapFilled) / total));
    const name = currentFile ? currentFile.name : "book.pdf";
    document.title = percent + "% · " + name;
  } else {
    setTitleForHeading(heading);
  }

  if (rawStage === "") announceStage("opening", "Opening the PDF.");
  else if (rawStage === "reading") announceStage("reading", "Reading pages.");
  else if (rawStage === "laying out") announceStage("laying out", "Laying out the book.");
  else if (rawStage === "rendering") announceStage("rendering", "Rendering pages.");
  else if (rawStage === "writing") announceStage("writing", "Writing the EPUB.");
  else if (rawStage === "validating") announceStage("validating", "Checking the EPUB.");
}

function finishRun(token, status) {
  if (token !== runToken) return;
  const blob = status && status.epub;
  if (!blob) {
    failRun(token, { code: "internal", message: "" });
    return;
  }
  stopClock();
  runActive = false;
  releaseResult();
  resultHandle = activeRun;
  objectURL = URL.createObjectURL(blob);
  renderResult(status, blob.size);
  showView("result");
  if (currentFile) {
    document.title = "Ready · " + epubName(currentFile.name);
  }
  announce("Your book is ready.");
}

function appendNote(list, text) {
  const item = document.createElement("li");
  item.textContent = text;
  list.appendChild(item);
}

function renderResult(status, blobSize) {
  if (!currentFile) return;
  const name = epubName(currentFile.name);
  resultFile.textContent = name;
  resultSize.textContent = formatSize(blobSize);

  const quality = status.quality || {};
  const signals = quality.signals || {};
  const factRows = [
    ["page read", "pages read", status.pages],
    ["chapter", "chapters", status.chapters],
    ["figure", "figures", signals.figureRegions],
    ["table", "tables", signals.recoveredTables],
    ["code block", "code blocks", signals.codeBlocks],
    ["footnote", "footnotes", signals.footnotes],
    ["link", "links", signals.links],
  ];
  facts.replaceChildren();
  const fragment = document.createDocumentFragment();
  for (const [one, many, raw] of factRows) {
    const value = Number(raw) || 0;
    if (value <= 0) continue;
    const row = document.createElement("div");
    const label = document.createElement("dt");
    label.textContent = value === 1 ? one : many;
    const count = document.createElement("dd");
    count.textContent = String(value);
    row.append(label, count);
    fragment.appendChild(row);
  }
  facts.appendChild(fragment);

  scoreEl.textContent = typeof quality.score === "number" ? String(quality.score) : "–";
  tierEl.textContent = tierLabel(quality.tier);

  const issues = Array.isArray(quality.issues) ? quality.issues : [];
  const warnings = issues.filter((issue) => issue && issue.severity === "warn");
  const info = issues.filter((issue) => issue && issue.severity === "info");

  warningsList.replaceChildren();
  warningsList.classList.toggle("is-clear", warnings.length === 0);
  if (warnings.length === 0) {
    appendNote(warningsList, "Nothing was flagged.");
  } else {
    for (const issue of warnings) appendNote(warningsList, issue.message || "");
  }

  carriedSection.hidden = info.length === 0;
  carriedList.replaceChildren();
  for (const issue of info) appendNote(carriedList, issue.message || "");

  download.href = objectURL;
  download.setAttribute("download", name);

  const hasKindle = status && status.kindle === true;
  kindleButton.hidden = !hasKindle;
  kindleNote.hidden = !hasKindle;
}

function tierLabel(tier) {
  switch (tier) {
    case "T1":
      return "Structured";
    case "T2":
      return "Reflowed";
    case "T3":
      return "Facsimile";
    default:
      return "Converted";
  }
}

function failRun(token, error) {
  if (token !== runToken) return;
  stopClock();
  runActive = false;
  activeRun = null;
  const code = error && error.code ? error.code : "";
  const message = error && error.message ? error.message : "";
  if (code === "password" || code === "password-too-long") {
    showPassword(message, code);
    return;
  }
  showFailed(code, message);
}

function showPassword(message, code) {
  const text = message || copy.passwordPrompt;
  passwordFile.textContent = currentFile ? currentFile.name : "";
  passwordSize.textContent = currentFile ? formatSize(currentFile.size) : "";
  passwordInput.value = "";
  passwordMessage.textContent = text;
  // The first prompt is not an error, and the view already says what to do.
  const rejected = code === "password-too-long" || runAttemptedPassword;
  passwordMessage.hidden = !rejected;
  if (rejected) {
    passwordInput.setAttribute("aria-invalid", "true");
  } else {
    passwordInput.removeAttribute("aria-invalid");
  }
  document.title = "Reflow: PDF to EPUB 3";
  announce(text);
  showView("password");
}

function failureSpec(code) {
  if (copy.failed && copy.failed[code]) return copy.failed[code];
  if (copy.unknownFailure && copy.knownCodes && !copy.knownCodes.includes(code)) {
    return copy.unknownFailure;
  }
  return undefined;
}

function showFailed(code, message) {
  const spec = failureSpec(code);
  let heading = message || copy.failedFallbackHeading;
  if (spec && spec.heading) heading = spec.heading;
  else if (copy.failedHeadings && copy.failedHeadings[code]) heading = copy.failedHeadings[code];
  const hint =
    (spec && spec.hint) ||
    (copy.failedHints && copy.failedHints[code]) ||
    copy.fallbackHint;
  const hideControls = !engine.supported;
  failedFileLine.hidden = !!(hideControls && spec && spec.hideFile);
  failedActions.hidden = !!(hideControls && spec && spec.hideActions);
  failedChoose.hidden = !!(hideControls && spec && spec.hideChoose);
  failedFile.textContent = currentFile ? currentFile.name : "";
  failedSize.textContent = currentFile ? formatSize(currentFile.size) : "";
  failedTitle.textContent = heading;
  failedHint.textContent = hint;
  retryButton.hidden = !(currentFile && canRetry(code));
  document.title = "Reflow: PDF to EPUB 3";
  announce(heading);
  showView("failed");
}

function canRetry(code) {
  const spec = failureSpec(code);
  if (spec && typeof spec.retry === "boolean") return spec.retry;
  if (copy.retryCodes && copy.retryCodes.includes(code)) return true;
  if (copy.retryUnknown) return !(copy.knownCodes && copy.knownCodes.includes(code));
  return false;
}

function cancelRun() {
  if (!runActive) return;
  runToken++;
  runActive = false;
  stopClock();
  if (activeRun && typeof activeRun.cancel === "function") activeRun.cancel();
  activeRun = null;
  document.title = "Reflow: PDF to EPUB 3";
  showView("idle");
  announce("Conversion canceled.");
}

function cancelFromRun(token) {
  if (token !== runToken) return;
  runToken++;
  runActive = false;
  activeRun = null;
  stopClock();
  document.title = "Reflow: PDF to EPUB 3";
  showView("idle");
  announce("Conversion canceled.");
}

cancelButton.addEventListener("click", cancelRun);

kindleButton.addEventListener("click", () => {
  if (kindleButton.getAttribute("aria-disabled") === "true") return;
  if (kindleBlob) {
    setKindleState("saved");
    saveKindleFile(kindleBlob);
    return;
  }
  requestKindle();
});

passwordForm.addEventListener("submit", (event) => {
  event.preventDefault();
  if (runActive || !currentFile) return;
  startConversion(currentFile, passwordInput.value, true);
});

passwordInput.addEventListener("input", () => {
  passwordInput.removeAttribute("aria-invalid");
});

retryButton.addEventListener("click", () => {
  if (runActive || !currentFile) return;
  startConversion(currentFile, currentPassword, false);
});

window.addEventListener("beforeunload", (event) => {
  if (!runActive) return;
  event.preventDefault();
  event.returnValue = "";
});

function hasFiles(event) {
  const dt = event.dataTransfer;
  if (!dt || !dt.types) return false;
  for (let i = 0; i < dt.types.length; i++) {
    if (dt.types[i] === "Files") return true;
  }
  return false;
}

function clearDrag() {
  dragDepth = 0;
  stage.classList.remove("is-over");
}

window.addEventListener("dragenter", (event) => {
  if (!engine.supported || !hasFiles(event)) return;
  event.preventDefault();
  dragDepth++;
  if (!runActive) stage.classList.add("is-over");
});

window.addEventListener("dragover", (event) => {
  if (!engine.supported || !hasFiles(event)) return;
  event.preventDefault();
  if (event.dataTransfer) event.dataTransfer.dropEffect = runActive ? "none" : "copy";
  if (runActive) stage.classList.remove("is-over");
  else stage.classList.add("is-over");
});

window.addEventListener("dragleave", (event) => {
  if (dragDepth > 0) dragDepth--;
  const leftWindow = event.relatedTarget === null && event.clientX <= 0 && event.clientY <= 0;
  if (dragDepth <= 0 || leftWindow) clearDrag();
});

window.addEventListener("drop", (event) => {
  event.preventDefault();
  clearDrag();
  if (!engine.supported || runActive) return;
  const files = event.dataTransfer && event.dataTransfer.files;
  if (files && files.length > 0) handleChosenFile(files[0]);
});

window.addEventListener("dragend", clearDrag);
window.addEventListener("blur", clearDrag);
window.addEventListener("keydown", (event) => {
  if (event.key === "Escape") clearDrag();
});

applyCopy();
resetKindle();
if (engine.supported) {
  showView("idle");
} else {
  showFailed("unsupported", "");
}
