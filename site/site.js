// Progressive enhancement only: every page reads in full without this file.

const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)");

// copyText copies text and names the result on the button for a moment. It never throws.
async function copyText(button, text) {
  try {
    await navigator.clipboard.writeText(text);
    button.textContent = "Copied";
  } catch {
    button.textContent = "Select it";
  }
  setTimeout(() => {
    button.textContent = "Copy";
  }, 1600);
}

function setupCopy() {
  for (const button of document.querySelectorAll("[data-copy]")) {
    const code = button.parentElement.querySelector("code");
    button.addEventListener("click", () => {
      void copyText(button, code.textContent);
    });
  }
}

function setupTabs() {
  for (const root of document.querySelectorAll("[data-switch]")) {
    const tabs = [...root.querySelectorAll('[role="tab"]')];
    const select = (tab) => {
      for (const other of tabs) {
        const on = other === tab;
        other.setAttribute("aria-selected", String(on));
        other.tabIndex = on ? 0 : -1;
        document.querySelector(`#${other.getAttribute("aria-controls")}`).hidden = !on;
      }
    };
    root.addEventListener("click", (event) => {
      const tab = event.target.closest('[role="tab"]');
      if (tab) {
        select(tab);
      }
    });
    root.addEventListener("keydown", (event) => {
      const index = tabs.indexOf(document.activeElement);
      if (index < 0) {
        return;
      }
      const step = { ArrowRight: 1, ArrowLeft: -1 }[event.key];
      if (!step) {
        return;
      }
      const next = tabs[(index + step + tabs.length) % tabs.length];
      next.focus();
      select(next);
    });
  }
}

function setupMapReveal() {
  const map = document.querySelector("[data-map]");
  if (!map) {
    return;
  }
  const observer = new IntersectionObserver(
    (entries) => {
      if (entries.some((entry) => entry.isIntersecting)) {
        map.classList.add("is-in");
        observer.disconnect();
      }
    },
    { rootMargin: "0px 0px -15% 0px" },
  );
  observer.observe(map);
}

// The hero field: premise words drift from scattered marks on the left into ordered rows on the right,
// the way a correction becomes a rule. Cell size matches --cell-w and --cell-h.
const CELL_W = 8;
const CELL_H = 16;
const FRAME_MS = 1000 / 30;
const RAMP = " .:-=+*#%@";
const WORDS = ["[always]", "[never]", "candidate", "seen 2", "active", "premise", "scope work", "quoted"];

// readTheme reads the field colors and font from the page tokens.
function readTheme() {
  const css = getComputedStyle(document.documentElement);
  const token = (name) => css.getPropertyValue(name).trim();
  return {
    tints: ["--color-glyph-1", "--color-glyph-2", "--color-glyph-3", "--color-glyph-4", "--color-accent-deep"].map(
      (name) => token(name),
    ),
    paper: token("--color-paper"),
    font: token("--font-outlier"),
  };
}

// cellValue is the brightness of one cell, 0 to 1. Lane rows order themselves toward the right.
function cellValue(frame, x, y) {
  const { cols, t } = frame;
  const across = x / cols;
  const wave = Math.sin(x * 0.07 + t * 0.6) * Math.cos(y * 0.23 - t * 0.4) + Math.sin((x + y * 2) * 0.031 + t * 0.3);
  const order = y % 4 === 1 ? across : across * 0.35;
  return ((wave + 2) / 4) * (0.3 + order * 0.6);
}

function drawRow(frame, y) {
  const { ctx, theme } = frame;
  for (let x = 0; x < frame.cols; x++) {
    const value = cellValue(frame, x, y);
    const index = Math.min(RAMP.length - 1, Math.floor(value * RAMP.length));
    if (index > 0) {
      ctx.fillStyle = theme.tints[Math.min(theme.tints.length - 1, Math.floor(value * theme.tints.length))];
      ctx.fillText(RAMP[index], x * CELL_W, y * CELL_H);
    }
  }
}

function drawWord(frame, y) {
  const { ctx, theme } = frame;
  const word = WORDS[Math.floor(y / 8 + frame.t / 4) % WORDS.length];
  const start = Math.floor(frame.cols * 0.72) + ((y * 7) % 9);
  ctx.fillStyle = theme.paper;
  ctx.fillRect(start * CELL_W - 4, y * CELL_H, word.length * CELL_W + 8, CELL_H);
  ctx.fillStyle = theme.tints[4];
  ctx.fillText(word, start * CELL_W, y * CELL_H);
}

// drawField draws one frame: { ctx, theme, cols, rows, t }, with t in seconds.
function drawField(frame) {
  const { ctx, theme } = frame;
  ctx.clearRect(0, 0, frame.cols * CELL_W, frame.rows * CELL_H);
  ctx.font = `12px ${theme.font}`;
  ctx.textBaseline = "top";
  for (let y = 0; y < frame.rows; y++) {
    drawRow(frame, y);
    if (y % 8 === 1) {
      drawWord(frame, y);
    }
  }
}

function fitCanvas(canvas, ctx) {
  const ratio = Math.min(window.devicePixelRatio || 1, 2);
  const { width, height } = canvas.getBoundingClientRect();
  canvas.width = Math.round(width * ratio);
  canvas.height = Math.round(height * ratio);
  ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
  return { cols: Math.ceil(width / CELL_W), rows: Math.ceil(height / CELL_H) };
}

function setupField() {
  const canvas = document.querySelector(".field");
  if (!canvas?.getContext) {
    return;
  }
  const ctx = canvas.getContext("2d");
  const theme = readTheme();
  const state = { size: fitCanvas(canvas, ctx), running: false, last: 0 };
  const tick = (now) => {
    if (!state.running) {
      return;
    }
    if (now - state.last >= FRAME_MS) {
      state.last = now;
      drawField({ ctx, theme, ...state.size, t: now / 1000 });
    }
    requestAnimationFrame(tick);
  };
  const start = () => {
    if (!state.running && !reduceMotion.matches) {
      state.running = true;
      requestAnimationFrame(tick);
    }
  };
  drawField({ ctx, theme, ...state.size, t: 0 });
  new ResizeObserver(() => {
    state.size = fitCanvas(canvas, ctx);
    drawField({ ctx, theme, ...state.size, t: state.last / 1000 });
  }).observe(canvas);
  new IntersectionObserver((entries) => {
    state.running = false;
    if (entries[0].isIntersecting) {
      start();
    }
  }).observe(canvas);
  reduceMotion.addEventListener("change", () => {
    state.running = false;
    start();
  });
}

setupCopy();
setupTabs();
setupMapReveal();
setupField();
