/**
 * The dithered dot field behind the design-test hero.
 *
 * A value-noise density field, thresholded with an 8x8 Bayer matrix, painted as
 * one ImageData at cell resolution and upscaled by CSS. The pointer adds a
 * dithered green halo with a per-cell flicker phase, which is the "the cloud
 * reacts when the mouse passes near" effect.
 *
 * Two deliberate choices, both learned the hard way:
 *
 * - **Phones never touch the canvas.** Below 640px the background is a baked
 *   PNG (`/design/hero-field-phone-*.png`). A live canvas meant an upscaled
 *   layer with a two-gradient `mask-composite` on every paint, which is what
 *   made the hero feel slow to scroll on a real phone.
 * - **The halo is its own colour, not amplified ink.** Amplifying the base ink
 *   piled dark dots into a blot in the light theme and blew pale ones into glare
 *   in the dark theme; tinting toward the brand green reads as a glow in both.
 */

export type PixelHeroStills = {
  light: HTMLImageElement;
  dark: HTMLImageElement;
};

export type PixelHeroOptions = {
  /** The scoped wrapper; theme + cell size are written on it, never on <html>. */
  host: HTMLElement;
  canvas: HTMLCanvasElement;
  stills: PixelHeroStills;
  themeToggle: HTMLButtonElement | null;
  promptInput: HTMLInputElement | null;
  storageKey?: string;
};

type Pointer = {
  x: number;
  y: number;
  /** vertical target, paired with `target` for x */
  ty: number;
  target: number;
  active: boolean;
};

const LATTICE = 256;
const OCTAVES = 5;
const LACUNARITY = 2.03;
const RADIUS = 92; // cells (~368px at 4px cells)
const RADIUS2 = RADIUS * RADIUS;
const PHONE_QUERY = "(max-width: 639px)";
const LONG_PLACEHOLDER = "Describe your brand — “a bike shop in Girona”";
const SHORT_PLACEHOLDER = "Describe your brand…";

function smoothstep(t: number): number {
  return t * t * (3 - 2 * t);
}

export function initPixelHero({
  host,
  canvas,
  stills,
  themeToggle,
  promptInput,
  storageKey = "smm.design.theme",
}: PixelHeroOptions): () => void {
  const maybeCtx = canvas.getContext("2d", { alpha: true });
  if (!maybeCtx) {
    // No 2D context (very old browser): the CSS still paints the hero, the
    // field just stays empty. Nothing to tear down.
    return () => {};
  }
  // Explicit alias: narrowing on `maybeCtx` does not survive into the hoisted
  // helpers below, so give them a non-nullable binding.
  const ctx: CanvasRenderingContext2D = maybeCtx;

  const maybeHero = canvas.closest<HTMLElement>(".hero");
  if (!maybeHero) return () => {};
  const hero: HTMLElement = maybeHero;

  let disposed = false;
  const cleanups: Array<() => void> = [];

  /** addEventListener that unregisters itself on teardown. */
  function on<E extends Event>(
    target: EventTarget,
    type: string,
    handler: (event: E) => void,
    options?: AddEventListenerOptions,
  ): void {
    const listener = handler as EventListener;
    target.addEventListener(type, listener, options);
    cleanups.push(() => target.removeEventListener(type, listener, options));
  }

  /* ───────────────────────────── deterministic lattice */
  const lattice = new Uint8Array(LATTICE * LATTICE);
  {
    let s = 0x9e3779b9 >>> 0;
    for (let i = 0; i < lattice.length; i++) {
      s = (Math.imul(s, 1664525) + 1013904223) >>> 0;
      lattice[i] = s >>> 24;
    }
  }

  function noise(x: number, y: number): number {
    const xi = Math.floor(x);
    const yi = Math.floor(y);
    const u = smoothstep(x - xi);
    const v = smoothstep(y - yi);
    const x0 = ((xi % LATTICE) + LATTICE) % LATTICE;
    const y0 = ((yi % LATTICE) + LATTICE) % LATTICE;
    const x1 = (x0 + 1) & (LATTICE - 1);
    const y1 = (y0 + 1) & (LATTICE - 1);
    const r0 = y0 * LATTICE;
    const r1 = y1 * LATTICE;
    const a = lattice[r0 + x0] / 255;
    const b = lattice[r0 + x1] / 255;
    const c = lattice[r1 + x0] / 255;
    const d = lattice[r1 + x1] / 255;
    return a + (b - a) * u + (c - a) * v + (a - b - c + d) * u * v;
  }

  function fbm(x: number, y: number): number {
    let sum = 0;
    let amp = 0.5;
    let scale = 1;
    for (let o = 0; o < OCTAVES; o++) {
      sum += amp * noise(x * scale + o * 11.3, y * scale - o * 6.7);
      scale *= LACUNARITY;
      amp *= 0.5;
    }
    return sum;
  }

  // 8x8 Bayer, normalised with a half-step offset so level 0 lights nothing.
  const BAYER = new Float32Array(64);
  {
    const m = [
      0, 32, 8, 40, 2, 34, 10, 42,
      48, 16, 56, 24, 50, 18, 58, 26,
      12, 44, 4, 36, 14, 46, 6, 38,
      60, 28, 52, 20, 62, 30, 54, 22,
      3, 35, 11, 43, 1, 33, 9, 41,
      51, 19, 59, 27, 49, 17, 57, 25,
      15, 47, 7, 39, 13, 45, 5, 37,
      63, 31, 55, 23, 61, 29, 53, 21,
    ];
    for (let i = 0; i < 64; i++) BAYER[i] = m[i] / 64 + 0.5 / 64;
  }

  /* ───────────────────────────── field state */
  let cols = 0;
  let rows = 0;
  let cell = 4;
  let field: Float32Array | null = null;
  let jitter: Float32Array | null = null;
  let starBase: Float32Array | null = null;
  let holeMask: Float32Array | null = null;
  let starPhase: Float32Array | null = null;
  let img: ImageData | null = null;
  let data: Uint8ClampedArray | null = null;

  let ink: [number, number, number] = [22, 24, 26];
  let starInk: [number, number, number] = [13, 127, 99];
  let alphaLo = 0.3;
  let alphaHi = 0.46;
  let alphaGhost = 0.1;
  let pointerBoost = 0.62;
  let haloInk: [number, number, number] = [13, 127, 99];
  let haloMaxA = 0.34;

  function readPalette(): void {
    const cs = getComputedStyle(host);
    const parseTriple = (v: string): [number, number, number] => {
      const parts = v.split(",").map((n) => parseFloat(n.trim()) || 0);
      return [parts[0] ?? 0, parts[1] ?? 0, parts[2] ?? 0];
    };
    const dot = cs.getPropertyValue("--dot").trim();
    if (dot) ink = parseTriple(dot);
    const star = cs.getPropertyValue("--dot-star").trim();
    if (star.startsWith("#") && star.length === 7) {
      starInk = [
        parseInt(star.slice(1, 3), 16),
        parseInt(star.slice(3, 5), 16),
        parseInt(star.slice(5, 7), 16),
      ];
    }
    const dark = host.dataset.theme === "dark";
    alphaLo = dark ? 0.17 : 0.22;
    alphaHi = dark ? 0.4 : 0.36;
    alphaGhost = dark ? 0.05 : 0.07;
    pointerBoost = dark ? 0.4 : 0.38;
    haloInk = dark ? [110, 232, 186] : [13, 127, 99];
    haloMaxA = dark ? 0.26 : 0.3;
  }

  function pickCell(w: number, h: number): number {
    let c = 4;
    while (Math.ceil(w / c) * Math.ceil(h / c) > 132000 && c < 12) c++;
    return c;
  }

  function build(w: number, h: number): void {
    cell = pickCell(w, h);
    cols = Math.ceil(w / cell);
    rows = Math.ceil(h / cell);

    canvas.width = cols;
    canvas.height = rows;
    canvas.style.width = cols * cell + "px";
    canvas.style.height = rows * cell + "px";
    host.style.setProperty("--cell", cell + "px");

    const n = cols * rows;
    field = new Float32Array(n);
    jitter = new Float32Array(n);
    starBase = new Float32Array(n);
    holeMask = new Float32Array(n);
    starPhase = new Float32Array(n);
    img = ctx.createImageData(cols, rows);
    data = img.data;

    // A second deterministic stream for per-cell randomness.
    let s = 0x1234567 >>> 0;
    const rnd = (): number => {
      s = (Math.imul(s, 1103515245) + 12345) >>> 0;
      return (s >>> 8) / 16777216;
    };
    for (let i = 0; i < n; i++) {
      jitter[i] = rnd();
      starPhase[i] = rnd() * 6.2831853;
    }

    // Density: fBm shaped by an ellipse behind the headline and faded at the
    // edges, with a soft superellipse "content hole" carved where the copy sits
    // so the cloud frames the text instead of fighting it.
    const aspect = w / h;
    for (let y = 0; y < rows; y++) {
      const ny = (y + 0.5) / rows;
      for (let x = 0; x < cols; x++) {
        const nx = (x + 0.5) / cols;
        const d = fbm(nx * 3.1 * Math.min(1.6, aspect), ny * 3.1);
        const ex = (nx - 0.5) / 0.72;
        const ey = (ny - 0.4) / 0.66;
        const radial = Math.max(0, 1 - Math.sqrt(ex * ex + ey * ey));
        const fadeBottom = 1 - 0.6 * smoothstep(Math.min(1, Math.max(0, (ny - 0.55) / 0.45)));

        const hx = Math.abs(nx - 0.5) / 0.34;
        const hy = Math.abs(ny - 0.44) / 0.44;
        const hd = Math.sqrt(Math.pow(hx, 2.4) + Math.pow(hy, 2.4));
        const hole = 1 - smoothstep(Math.min(1, hd));

        const shaped = d * (0.34 + 0.66 * radial) * fadeBottom * (1 - 0.86 * hole);
        field[y * cols + x] = Math.max(0, (shaped - 0.26) * 2.6);
        holeMask[y * cols + x] = hole;
      }
    }

    // Stars: sparse single dots and the odd plus, only where the cloud is dense.
    const starCount = Math.round(n / 620);
    let placed = 0;
    let guard = 0;
    while (placed < starCount && guard < starCount * 40) {
      guard++;
      const x = 2 + Math.floor(rnd() * (cols - 4));
      const y = 2 + Math.floor(rnd() * (rows - 4));
      const i = y * cols + x;
      if (field[i] < 0.12) continue;
      const plus = rnd() < 0.075;
      const bright = 0.55 + rnd() * 0.45;
      starBase[i] = Math.max(starBase[i], bright);
      if (plus) {
        const arm = bright * 0.42;
        if (x > 1) starBase[i - 1] = Math.max(starBase[i - 1], arm);
        if (x < cols - 1) starBase[i + 1] = Math.max(starBase[i + 1], arm);
        if (y > 1) starBase[i - cols] = Math.max(starBase[i - cols], arm);
        if (y < rows - 1) starBase[i + cols] = Math.max(starBase[i + cols], arm);
      }
      placed++;
    }
  }

  /* ───────────────────────────── pointer, in cell space */
  const pointer: Pointer = { x: -1e6, y: -1e6, ty: -1e6, target: -1e6, active: false };

  function setPointer(clientX: number, clientY: number): void {
    const r = canvas.getBoundingClientRect();
    pointer.target = (clientX - r.left) / cell;
    pointer.ty = (clientY - r.top) / cell;
    pointer.active = true;
  }

  on<PointerEvent>(
    window,
    "pointermove",
    (e) => {
      if (!pointer.active) {
        pointer.x = e.clientX;
        pointer.y = e.clientY;
      }
      setPointer(e.clientX, e.clientY);
    },
    { passive: true },
  );

  on<PointerEvent>(window, "pointerleave", () => {
    pointer.active = false;
    pointer.target = -1e6;
    pointer.ty = -1e6;
  });

  let raf = 0;
  let last = 0;
  let visible = true;
  const t0 = performance.now();

  function draw(now: number): void {
    if (!field || !jitter || !starBase || !holeMask || !starPhase || !img || !data) return;
    const time = (now - t0) / 1000;

    // ease the pointer so the halo trails instead of snapping
    pointer.x += (pointer.target - pointer.x) * 0.22;
    pointer.y += (pointer.ty - pointer.y) * 0.22;
    const px = pointer.x;
    const py = pointer.y;
    const pointerLive = Math.abs(px) < cols + RADIUS && Math.abs(py) < rows + RADIUS;

    const [ir, ig, ib] = ink;
    const [sr, sg, sb] = starInk;
    const [hr, hg, hb] = haloInk;
    const twinkle = time * 1.9;

    for (let y = 0; y < rows; y++) {
      const dy = y - py;
      const dy2 = dy * dy;
      const rowNear = pointerLive && dy2 < RADIUS2;
      const rowOff = y * cols;
      const band = (y & 7) << 3;
      for (let x = 0; x < cols; x++) {
        const i = rowOff + x;
        let level = field[i];
        let tint = 0;
        let flick = 0;
        let haloLevel = 0;

        if (rowNear) {
          const dx = x - px;
          const d2 = dx * dx + dy2;
          if (d2 < RADIUS2) {
            const f = 1 - Math.sqrt(d2) / RADIUS;
            const w = f * f;
            flick = 0.55 + 0.45 * Math.sin(time * 8.5 + jitter[i] * 6.2831853);
            // Fades where the copy sits, so hovering the headline reacts without
            // ever making the text harder to read.
            const readable = 1 - 0.55 * holeMask[i];
            level += w * (0.1 + 0.26 * flick) * pointerBoost * readable;
            tint = Math.min(1, w * 2.1) * readable;
            // Dithered, not flooded: compared against the Bayer threshold below,
            // so the ring keeps the field's gaps instead of becoming a solid disc.
            haloLevel = w * (0.55 + 0.45 * flick) * readable;
          }
        }

        const thr = BAYER[band | (x & 7)];
        let a = 0;
        if (level > thr) {
          a = alphaLo + alphaHi * Math.min(1, level);
        } else if (level > 0 && level + 0.12 > thr) {
          a = alphaGhost;
        }
        // Halo dots: same dithering rule, own ceiling, so it reads as light
        // rather than a blot (light theme) or glare (dark theme).
        if (tint > 0.02 && haloLevel > thr) {
          const haloA = (0.35 + 0.65 * tint) * haloMaxA * (0.6 + 0.4 * flick);
          if (haloA > a) a = haloA;
        }

        let r = ir;
        let g = ig;
        let b = ib;
        if (tint > 0) {
          r = (ir + (hr - ir) * tint) | 0;
          g = (ig + (hg - ig) * tint) | 0;
          b = (ib + (hb - ib) * tint) | 0;
        }

        const sb0 = starBase[i];
        if (sb0 > 0) {
          const tw = 0.35 + 0.65 * Math.sin(twinkle + starPhase[i]);
          const sa = sb0 * (0.45 + 0.55 * tw * tw);
          if (sa > a) {
            a = sa;
            r = sr;
            g = sg;
            b = sb;
          }
        }

        const p = i << 2;
        data[p] = r;
        data[p + 1] = g;
        data[p + 2] = b;
        data[p + 3] = a > 0 ? (a * 255) | 0 : 0;
      }
    }

    ctx.putImageData(img, 0, 0);
  }

  function loop(now: number): void {
    raf = 0;
    if (disposed || !visible) return;
    // 30fps is plenty for a field this slow, and halves the battery cost.
    if (now - last < 30) {
      raf = requestAnimationFrame(loop);
      return;
    }
    last = now;
    draw(now);
    raf = requestAnimationFrame(loop);
  }

  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)");
  const phone = window.matchMedia(PHONE_QUERY);

  function animated(): boolean {
    return !reduced.matches && !phone.matches;
  }

  function scheduleRedraw(): void {
    if (!field) return;
    draw(performance.now());
    if (!animated()) return;
    if (!raf) raf = requestAnimationFrame(loop);
  }

  let stillsLoaded = false;
  function ensureStills(): void {
    if (stillsLoaded) return;
    stillsLoaded = true;
    stills.light.classList.add("field-still--light");
    stills.light.src = "/design/hero-field-phone-light.png";
    stills.dark.classList.add("field-still--dark");
    stills.dark.src = "/design/hero-field-phone-dark.png";
  }

  function resize(): void {
    if (disposed) return;
    const r = hero.getBoundingClientRect();
    const w = Math.max(1, Math.round(r.width));
    const h = Math.max(1, Math.round(r.height));
    readPalette();

    // Phones never touch the canvas: the background is a baked image, so there
    // is nothing to compute and nothing to repaint while scrolling.
    if (phone.matches) {
      cancelAnimationFrame(raf);
      raf = 0;
      field = null;
      ensureStills();
      return;
    }

    build(w, h);
    draw(performance.now());
    if (animated()) {
      if (!raf) raf = requestAnimationFrame(loop);
    } else {
      cancelAnimationFrame(raf);
      raf = 0;
    }
  }

  function applyTheme(name: "light" | "dark"): void {
    host.dataset.theme = name;
    themeToggle?.setAttribute("aria-pressed", String(name === "dark"));
    try {
      localStorage.setItem(storageKey, name);
    } catch {
      // private mode: the theme just does not persist
    }
    readPalette();
    scheduleRedraw();
  }

  if (themeToggle) {
    on<MouseEvent>(themeToggle, "click", () => {
      applyTheme(host.dataset.theme === "dark" ? "light" : "dark");
    });
  }

  let resizeTimer = 0;
  on<UIEvent>(
    window,
    "resize",
    () => {
      clearTimeout(resizeTimer);
      resizeTimer = window.setTimeout(resize, 140);
    },
    { passive: true },
  );

  // Stop the loop while the hero is off-screen.
  let observer: IntersectionObserver | null = null;
  if ("IntersectionObserver" in window) {
    observer = new IntersectionObserver(
      (entries) => {
        visible = entries[0]?.isIntersecting ?? true;
        if (visible && animated() && !raf) raf = requestAnimationFrame(loop);
        if (!visible && raf) {
          cancelAnimationFrame(raf);
          raf = 0;
        }
      },
      { threshold: 0 },
    );
    observer.observe(hero);
  }

  on<Event>(document, "visibilitychange", () => {
    if (document.hidden) {
      cancelAnimationFrame(raf);
      raf = 0;
    } else if (visible && animated() && !raf) {
      raf = requestAnimationFrame(loop);
    }
  });

  on<MediaQueryListEvent>(reduced, "change", resize);
  on<MediaQueryListEvent>(phone, "change", resize);

  // Fonts change the hero height, so re-measure once they land.
  if (document.fonts?.ready) {
    void document.fonts.ready.then(() => resize());
  }

  /* a long placeholder is clipped on a phone, so shorten it there */
  function syncPlaceholder(): void {
    if (!promptInput) return;
    promptInput.placeholder = phone.matches ? SHORT_PLACEHOLDER : LONG_PLACEHOLDER;
  }
  syncPlaceholder();
  on<MediaQueryListEvent>(phone, "change", syncPlaceholder);

  /* saved theme, applied before the first field paint */
  let saved: string | null = null;
  try {
    saved = localStorage.getItem(storageKey);
  } catch {
    saved = null;
  }
  host.dataset.theme = saved === "dark" ? "dark" : "light";
  themeToggle?.setAttribute("aria-pressed", String(saved === "dark"));

  readPalette();
  resize();

  return () => {
    disposed = true;
    cancelAnimationFrame(raf);
    raf = 0;
    window.clearTimeout(resizeTimer);
    observer?.disconnect();
    for (const fn of cleanups) fn();
  };
}
