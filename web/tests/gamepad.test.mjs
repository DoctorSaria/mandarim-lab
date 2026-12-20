import assert from "node:assert/strict";
import test from "node:test";
import { bindGamepad } from "../static/js/gamepad.js";

test("Select switches between rating and browsing without sharing face-button actions", (t) => {
  const events = [];
  const classes = new Set();
  const label = { textContent: "Estudo" };
  const body = { matches: () => false, parentElement: null };
  const menu = { open: false, addEventListener() {} };
  const makeButton = (name, left, grade = false) => ({
    tabIndex: 0,
    parentElement: body,
    matches: (selector) => selector !== ":disabled" && !(grade && selector.includes("[data-gamepad-grade]")),
    getClientRects: () => [1],
    getBoundingClientRect: () => ({ left, top: 20, width: 10, height: 10 }),
    closest: () => null,
    focus() { document.activeElement = this; },
    blur() { document.activeElement = body; },
    click: () => events.push(name),
  });
  const sentence = makeButton("sentence", 0);
  const grade = makeButton("grade clicked", 40, true);
  const dictionary = makeButton("dictionary", 80);
  const document = {
    body,
    activeElement: sentence,
    getElementById: () => menu,
    querySelector: () => label,
    querySelectorAll: (selector) => selector.startsWith("dialog") ? [] : [sentence, grade, dictionary],
    addEventListener() {},
    hasFocus: () => true,
    documentElement: { classList: {
      add: (name) => classes.add(name),
      toggle: (name, enabled) => enabled ? classes.add(name) : classes.delete(name),
    } },
  };
  const pad = { connected: true, mapping: "standard", index: 0, axes: [0, 0, 0, 0] };
  let nextFrame;
  const globals = { document, window: { addEventListener() {} }, navigator: { getGamepads: () => [pad] },
    requestAnimationFrame: (poll) => { nextFrame = poll; return 1; } };
  for (const [key, value] of Object.entries(globals)) {
    const previous = Object.getOwnPropertyDescriptor(globalThis, key);
    Object.defineProperty(globalThis, key, { value, configurable: true });
    t.after(() => previous ? Object.defineProperty(globalThis, key, previous) : delete globalThis[key]);
  }

  bindGamepad({
    study: () => ({ answer: (rating) => events.push(rating), audio: () => events.push("audio"), undo: () => events.push("undo") }),
    close: () => events.push("back"),
  });
  let now = 0;
  function frame(...buttons) {
    pad.buttons = Array.from({ length: 16 }, (_, index) => ({ pressed: buttons.includes(index) }));
    nextFrame(now += 20);
  }
  function press(...buttons) { frame(...buttons); frame(); }

  press(15); // Right cannot move focus in study mode.
  assert.equal(document.activeElement, sentence);
  press(0); // A rates Good even though a speaker is focused.
  assert.deepEqual(events, [3]);

  frame(8, 0); // View/Select wins over A, and holding A cannot act after the switch.
  frame(0);
  frame();
  assert.equal(label.textContent, "Seleção");
  assert.ok(classes.has("gamepad-study-selecting"));
  assert.deepEqual(events, [3]);
  press(0);
  press(2);
  press(3);
  press(5);
  press(6);
  press(15);
  assert.equal(document.activeElement, dictionary);
  press(0);
  grade.focus();
  press(0);
  assert.deepEqual(events, [3, "sentence", "dictionary"]);

  press(1); // B leaves selection without rating Again or leaving the page.
  assert.equal(label.textContent, "Estudo");
  assert.ok(!classes.has("gamepad-study-selecting"));
  press(1);
  press(5);
  press(6);
  assert.deepEqual(events, [3, "sentence", "dictionary", 1, "audio", "undo"]);

  press(8);
  assert.equal(label.textContent, "Seleção");
  press(8);
  assert.equal(label.textContent, "Estudo");
});
