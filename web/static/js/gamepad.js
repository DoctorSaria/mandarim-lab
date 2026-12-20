const BUTTONS = {
  A: 0, B: 1, X: 2, Y: 3, LB: 4, RB: 5, LT: 6, Select: 8,
  up: 12, down: 13, left: 14, right: 15,
};
export const ratingButtons = ["B", "X", "A", "Y"];

const FOCUSABLE = "a[href], button, input, select, textarea, summary, [tabindex]";
const STUDY_SELECTABLE = `:is(${FOCUSABLE}):not([data-gamepad-grade])`;
const DIRECTIONS = { up: [0, -1], down: [0, 1], left: [-1, 0], right: [1, 0] };

function visible(element) {
  return Boolean(element?.getClientRects().length && !element.closest("[hidden], [aria-hidden=true], [inert]"));
}

function canSelect(element, selector) {
  return element?.matches(selector) && visible(element) && element.tabIndex >= 0 && !element.matches(":disabled");
}

function browseFocus(root, direction, selector) {
  const targets = [...root.querySelectorAll(selector)].filter((el) => canSelect(el, selector));
  if (!targets.length) return;
  const current = document.activeElement;
  const center = (el) => {
    const rect = el.getBoundingClientRect();
    return [rect.left + rect.width / 2, rect.top + rect.height / 2];
  };
  if (!targets.includes(current)) {
    const first = targets.find((el) => {
      const [, y] = center(el);
      return y >= 0 && y <= innerHeight;
    }) || targets[0];
    first.focus();
    return;
  }
  const [x, y] = center(current);
  const [dx, dy] = DIRECTIONS[direction];
  let next;
  let best = Infinity;
  for (const candidate of targets) {
    const [cx, cy] = center(candidate);
    const along = (cx - x) * dx + (cy - y) * dy;
    if (along <= 2) continue;
    const across = Math.abs((cx - x) * dy - (cy - y) * dx);
    const score = along + 2 * across + across * across / along;
    if (score < best) {
      best = score;
      next = candidate;
    }
  }
  next?.focus();
}

function currentLayer(menu) {
  if (menu.open) return menu;
  const layers = document.querySelectorAll("dialog[open], [role=dialog][aria-modal=true], [data-gamepad-layer]");
  return [...layers].findLast(visible) || null;
}

function scrollContainer(root) {
  let element = document.activeElement;
  while (element && element !== document.body) {
    if (element.scrollHeight > element.clientHeight + 2 && /auto|scroll/.test(getComputedStyle(element).overflowY)) return element;
    element = element.parentElement;
  }
  if (root !== document) {
    return [...root.querySelectorAll("*")].find((el) =>
      el.scrollHeight > el.clientHeight + 2 && /auto|scroll/.test(getComputedStyle(el).overflowY)) || root;
  }
  return document.scrollingElement;
}

export function bindGamepad({ study, close, ready = () => true }) {
  const menu = document.getElementById("gamepad-menu");
  if (!menu || typeof navigator.getGamepads !== "function") return;

  let frame = 0;
  let activePad = null;
  let selectingStudy = false;
  const studyModeLabel = document.querySelector("[data-gamepad-study-mode]");
  const held = new Map();
  let repeating = "";
  let repeatAt = 0;
  document.addEventListener("pointerdown", () => document.documentElement.classList.remove("gamepad-active"));
  menu.addEventListener("click", (event) => {
    if (event.target === menu || event.target.closest("[data-gamepad-close], a, [data-gamepad-tab]")) menu.close();
  });

  function setStudySelection(selecting) {
    selectingStudy = selecting;
    document.documentElement.classList.toggle("gamepad-study-selecting", selecting);
    if (studyModeLabel) studyModeLabel.textContent = selecting ? "Seleção" : "Estudo";
    const focused = document.activeElement;
    if (!selecting && focused?.matches(FOCUSABLE)) focused.blur();
  }

  function command(name) {
    if (name === "LB") {
      if (menu.open) menu.close();
      else menu.showModal();
      return;
    }

    const layer = currentLayer(menu);
    const actions = layer ? null : study();
    if (name in DIRECTIONS) {
      if (!actions || selectingStudy) {
        browseFocus(layer || document, name, actions ? STUDY_SELECTABLE : FOCUSABLE);
      }
      return;
    }
    const target = document.activeElement;
    if (layer) {
      if (name === "A" && layer.contains(target)) target.click();
      if (name === "B") {
        if (layer.matches("dialog")) layer.close();
        else close(layer);
      }
      return;
    }

    if (actions) {
      if (name === "Select") return setStudySelection(!selectingStudy);
      if (selectingStudy) {
        if (name === "A" && canSelect(target, STUDY_SELECTABLE)) target.click();
        if (name === "B") setStudySelection(false);
        return;
      }
      if (name === "RB") return actions.audio();
      if (name === "LT") return actions.undo();
      const rating = ratingButtons.indexOf(name) + 1;
      if (rating > 0) actions.answer(rating);
      return;
    }
    if (name === "A" && target.matches(FOCUSABLE) && visible(target)) target.click();
    if (name === "B") close();
  }

  function poll(now) {
    frame = 0;
    if (document.hidden) return;
    let pads;
    try {
      pads = Array.from(navigator.getGamepads()).filter((pad) => pad?.connected && pad.mapping === "standard");
    } catch {
      return;
    }
    if (!pads.length) {
      held.clear();
      activePad = null;
      document.documentElement.classList.remove("gamepad-active");
      return;
    }
    frame = requestAnimationFrame(poll);
    for (const index of held.keys()) {
      if (!pads.some((pad) => pad.index === index)) held.delete(index);
    }

    const inputs = [];
    for (const pad of pads) {
      const before = held.get(pad.index) || new Set();
      const down = new Set(Object.keys(BUTTONS).filter((name) => pad.buttons[BUTTONS[name]]?.pressed));
      const [x, y] = pad.axes;
      if (Math.abs(x) > 0.65 && Math.abs(x) > Math.abs(y)) down.add(x < 0 ? "left" : "right");
      if (Math.abs(y) > 0.65 && Math.abs(y) >= Math.abs(x)) down.add(y < 0 ? "up" : "down");
      const pressed = [...down].filter((name) => !before.has(name));
      const scrolling = Math.abs(pad.axes[3]) > 0.24 ? pad.axes[3] : 0;
      held.set(pad.index, down);
      inputs.push({ index: pad.index, down, pressed, scrolling });
    }
    if (!document.hasFocus() || !ready()) {
      repeating = "";
      return;
    }
    const input = inputs.find((item) => item.pressed.length) ||
      inputs.find((item) => item.index === activePad && (item.down.size || item.scrolling)) ||
      inputs.find((item) => item.scrolling);
    if (!input) {
      repeating = "";
      return;
    }
    activePad = input.index;
    document.documentElement.classList.add("gamepad-active");
    // Mode changes take priority over any face button pressed in the same frame.
    const action = ["LB", "Select", "LT", "RB", ...ratingButtons].find((name) => input.pressed.includes(name));
    const direction = [...input.down].find((name) => name in DIRECTIONS);
    if (direction) {
      if (direction !== repeating || now >= repeatAt) {
        command(direction);
        repeatAt = now + (direction === repeating ? 120 : 320);
        repeating = direction;
      }
    } else {
      repeating = "";
    }
    // Holding a face button never grades twice.
    if (action) command(action);
    if (input.scrolling) scrollContainer(currentLayer(menu) || document)?.scrollBy(0, input.scrolling * 13);
  }

  function start() {
    if (!frame && !document.hidden) frame = requestAnimationFrame(poll);
  }
  window.addEventListener("gamepadconnected", start);
  window.addEventListener("focus", start);
  document.addEventListener("visibilitychange", start);
  start();
}
