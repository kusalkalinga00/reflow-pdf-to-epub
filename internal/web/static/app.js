"use strict";

const stage = document.getElementById("stage");
const views = {
  idle: document.getElementById("view-idle"),
  working: document.getElementById("view-working"),
  password: document.getElementById("view-password"),
  failed: document.getElementById("view-failed"),
  result: document.getElementById("view-result"),
};

let firstView = true;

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
    document.getElementById("password").focus();
    return;
  }
  const heading = views[name].querySelector("h1, h2");
  if (heading) heading.focus();
}

showView("idle");
