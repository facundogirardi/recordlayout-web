import "./theme.css";
import "./app.css";
import { analyze, ApiError, cobol, detect, download, samples, type AnalyzeInput } from "./api";
import { byId, fmt, h } from "./dom";
import { isView, languageName, percent, renderHeader, renderRecords } from "./render";
import { setupTheme } from "./theme";
import type { AnalyzeResponse, ExportFormat } from "./types";

const form = byId<HTMLFormElement>("form");
const programInput = byId<HTMLInputElement>("program-file");
const drop = byId<HTMLDivElement>("drop");
const sourceArea = byId<HTMLTextAreaElement>("source");
const nameInput = byId<HTMLInputElement>("name");
const libraryInput = byId<HTMLInputElement>("library");
const libraryList = byId<HTMLUListElement>("library-list");
const languageSelect = byId<HTMLSelectElement>("language");
const expandCheck = byId<HTMLInputElement>("expand");
const detected = byId<HTMLSpanElement>("detected");
const analyzeButton = byId<HTMLButtonElement>("analyze");
const result = byId<HTMLDivElement>("result");

setupTheme(document.getElementById("theme"));

/** Estado vacío inicial (definido en index.html), para restaurarlo al limpiar. */
const emptyState = [...result.childNodes].map((n) => n.cloneNode(true));

/** Estado de la sesión: el programa se guarda como texto para poder editarlo antes de analizar. */
const state = {
  library: new Map<string, File>(),
  last: null as { input: AnalyzeInput; res: AnalyzeResponse } | null,
};

function currentInput(): AnalyzeInput {
  return {
    program: null,
    source: sourceArea.value,
    name: nameInput.value.trim(),
    library: [...state.library.values()],
    language: languageSelect.value,
    expand: expandCheck.checked,
  };
}

// ---------- programa ----------

async function loadProgram(file: File): Promise<void> {
  sourceArea.value = await readText(file);
  nameInput.value = file.name;
  void runDetect();
}

/** Lee como UTF-8 y, si hay caracteres inválidos, como Latin-1 (exportaciones típicas del mainframe). */
async function readText(file: File): Promise<string> {
  const buf = await file.arrayBuffer();
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(buf);
  } catch {
    return new TextDecoder("iso-8859-1").decode(buf);
  }
}

programInput.addEventListener("change", () => {
  const f = programInput.files?.[0];
  if (f) void loadProgram(f);
  programInput.value = "";
});

for (const ev of ["dragenter", "dragover"] as const) {
  drop.addEventListener(ev, (e) => {
    e.preventDefault();
    drop.classList.add("over");
  });
}
for (const ev of ["dragleave", "drop"] as const) {
  drop.addEventListener(ev, () => drop.classList.remove("over"));
}
drop.addEventListener("drop", (e) => {
  e.preventDefault();
  const files = [...(e.dataTransfer?.files ?? [])];
  const [first, ...rest] = files;
  if (!first) return;
  void loadProgram(first);
  // Si sueltan varios archivos, el primero es el programa y el resto va a la biblioteca.
  if (rest.length > 0) addLibrary(rest);
});

// ---------- detección en vivo ----------

let detectTimer: number | undefined;
let detectAbort: AbortController | null = null;

async function runDetect(): Promise<void> {
  detectAbort?.abort();
  const src = sourceArea.value;
  if (!src.trim()) {
    setBadge("sin detectar", "muted");
    return;
  }
  detectAbort = new AbortController();
  try {
    const d = await detect(src, detectAbort.signal);
    if (d.lenguaje === "desconocido") setBadge("lenguaje no reconocido", "warn");
    else setBadge(`${languageName(d.lenguaje)} · ${percent(d.confianza)}`, "ok");
  } catch (e) {
    if (e instanceof DOMException && e.name === "AbortError") return;
    setBadge("error al detectar", "warn");
  }
}

function setBadge(text: string, tone: string): void {
  detected.textContent = text;
  detected.className = `badge ${tone}`;
}

sourceArea.addEventListener("input", () => {
  window.clearTimeout(detectTimer);
  detectTimer = window.setTimeout(() => void runDetect(), 400);
});

// ---------- biblioteca ----------

function addLibrary(files: File[]): void {
  for (const f of files) state.library.set(f.name.toUpperCase(), f);
  renderLibrary();
}

function renderLibrary(): void {
  libraryList.replaceChildren(
    ...[...state.library.entries()].map(([key, f]) => {
      const remove = h("button", { type: "button", class: "chip-x", "aria-label": `Quitar ${f.name}` }, "×");
      remove.addEventListener("click", () => {
        state.library.delete(key);
        renderLibrary();
      });
      return h("li", { class: "chip" }, f.name, remove);
    }),
  );
}

libraryInput.addEventListener("change", () => {
  addLibrary([...(libraryInput.files ?? [])]);
  libraryInput.value = "";
});

// ---------- análisis ----------

let filter = "";

function showError(message: string): void {
  result.replaceChildren(h("div", { class: "error", role: "alert" }, h("strong", {}, "No se pudo analizar. "), message));
}

function show(input: AnalyzeInput, res: AnalyzeResponse): void {
  state.last = { input, res };
  const all = res.documento.registros ?? [];
  // Solo los diseños propios se exportan: las vistas DDM de Natural quedan afuera.
  const exportable = all.flatMap((r, i) => (isView(r) ? [] : [i]));
  const views = all.filter(isView);
  // Diseños elegidos (índices sobre "all"). Arrancan todos los exportables marcados.
  const selected = new Set(exportable);
  // Si el programa solo tiene vistas DDM no hay nada que elegir: se muestran todas.
  const shown = exportable.length > 0 ? selected : undefined;

  const search = h("input", { type: "search", placeholder: "Filtrar campos…", value: filter, "aria-label": "Filtrar campos" });
  const records = h("div", { class: "records" }, ...renderRecords(res, filter, shown));
  const redraw = () => records.replaceChildren(...renderRecords(res, filter, shown));
  search.addEventListener("input", () => {
    filter = search.value;
    redraw();
  });

  const sep = h(
    "select",
    { "aria-label": "Separador CSV" },
    h("option", { value: "," }, "CSV con coma"),
    h("option", { value: ";" }, "CSV con punto y coma (Excel)"),
  );
  const buttons: HTMLButtonElement[] = [];
  const exportButton = (label: string, format: ExportFormat) => {
    const b = h("button", { type: "button" }, label);
    b.addEventListener("click", async () => {
      b.disabled = true;
      try {
        // Con todos los exportables marcados no se manda la lista: el servidor exporta todos (sin vistas).
        const pick = selected.size === exportable.length ? [] : [...selected].sort((a, z) => a - z);
        await download(input, format, sep.value, pick);
      } catch (e) {
        showError(e instanceof Error ? e.message : String(e));
      } finally {
        b.disabled = selected.size === 0;
      }
    });
    buttons.push(b);
    return b;
  };

  // ---------- Natural -> COBOL (File Manager solo admite copybooks COBOL) ----------
  const isNatural = res.documento.lenguaje === "natural";
  const cobolOut = h("div", { class: "cobol-out", hidden: true });
  const cobolButton = h("button", { type: "button", class: "primary" }, "Convertir a COBOL");
  const pickNow = () => (selected.size === exportable.length ? [] : [...selected].sort((a, z) => a - z));
  cobolButton.addEventListener("click", async () => {
    cobolButton.disabled = true;
    try {
      const out = await cobol(input, pickNow());
      const copy = h("button", { type: "button" }, "Copiar");
      copy.addEventListener("click", async () => {
        await navigator.clipboard.writeText(out.copybook);
        copy.textContent = "Copiado ✓";
        setTimeout(() => (copy.textContent = "Copiar"), 1500);
      });
      const parts: Node[] = [h("div", { class: "actions" }, copy, exportButton("Descargar .cpy", "cobol"))];
      if (out.advertencias.length) parts.push(h("ul", { class: "cobol-warn" }, ...out.advertencias.map((w) => h("li", {}, w))));
      parts.push(h("pre", { class: "cobol-pre" }, out.copybook));
      cobolOut.replaceChildren(...parts);
      cobolOut.hidden = false;
    } catch (e) {
      showError(e instanceof Error ? e.message : String(e));
    } finally {
      cobolButton.disabled = selected.size === 0;
    }
  });
  const cobolBox = isNatural
    ? h(
        "div",
        { class: "cobol-box" },
        h(
          "div",
          { class: "row-between" },
          h(
            "div",
            {},
            h("strong", {}, "Diseño COBOL para File Manager"),
            h("p", { class: "muted" }, "Convierte los diseños Natural elegidos en un copybook COBOL con las mismas posiciones (A→X, N→9 zoned, P→COMP-3, I→COMP-5, D/T→COMP-3)."),
          ),
          cobolButton,
        ),
        cobolOut,
      )
    : null;

  // ---------- selección de diseños ----------
  const counter = h("span", { class: "badge" });
  const checks = new Map<number, HTMLInputElement>();
  const list = h(
    "div",
    { class: "pick-list" },
    ...exportable.map((i) => {
      const r = all[i]!;
      const box = h("input", { type: "checkbox", checked: true, "aria-label": `Exportar ${r.registro}` });
      box.addEventListener("change", () => {
        if (box.checked) selected.add(i);
        else selected.delete(i);
        sync();
      });
      checks.set(i, box);
      return h(
        "label",
        { class: "pick" },
        box,
        h(
          "span",
          { class: "pick-body" },
          h("span", { class: "pick-name", title: r.registro }, r.registro),
          h("span", { class: "pick-meta" }, [r.seccion, `${fmt.format(r.longitud)} bytes`].filter(Boolean).join(" · ")),
        ),
      );
    }),
  );
  const setAll = (on: boolean) => {
    for (const [i, c] of checks) {
      c.checked = on;
      if (on) selected.add(i);
      else selected.delete(i);
    }
    sync();
  };
  const allButton = h("button", { type: "button", class: "ghost" }, "Todos");
  const noneButton = h("button", { type: "button", class: "ghost" }, "Ninguno");
  allButton.addEventListener("click", () => setAll(true));
  noneButton.addEventListener("click", () => setAll(false));
  function sync(): void {
    counter.textContent = `${selected.size} de ${exportable.length}`;
    counter.className = selected.size === 0 ? "badge warn" : "badge accent";
    for (const b of buttons) b.disabled = selected.size === 0;
    cobolButton.disabled = selected.size === 0;
    // La conversión mostrada corresponde a la selección anterior: se oculta hasta volver a convertir.
    cobolOut.hidden = true;
    redraw();
  }

  const exportBar = h(
    "div",
    { class: "actions" },
    exportButton("JSON", "documento"),
    exportButton("CSV campos", "csv"),
    exportButton("CSV totales", "totales-csv"),
    sep,
  );
  const viewsNote =
    views.length > 0
      ? h(
          "p",
          { class: "views-note" },
          `${views.length === 1 ? "Vista DDM" : "Vistas DDM"} (no se exportan; sus formatos están en el DDM): `,
          ...views.flatMap((v, k) => [k > 0 ? ", " : "", h("code", {}, v.registro)]),
        )
      : null;

  result.replaceChildren(
    h(
      "div",
      { class: "result-head fade-in" },
      h(
        "h2",
        {},
        h("code", {}, res.documento.fuente || "programa"),
        " ",
        h("span", { class: "badge accent" }, languageName(res.documento.lenguaje)),
      ),
    ),
    ...renderHeader(res),
    ...(exportable.length > 0
      ? [
          h(
            "section",
            { class: "block export-box" },
            h(
              "div",
              { class: "row-between" },
              h("h2", {}, "Diseños a exportar ", counter),
              exportable.length > 1 ? h("div", { class: "actions" }, allButton, noneButton) : null,
            ),
            exportable.length > 1 ? list : null,
            viewsNote,
            exportBar,
            cobolBox,
          ),
        ]
      : viewsNote
        ? [h("section", { class: "block export-box" }, viewsNote)]
        : []),
    h("div", { class: "row-between block" }, h("h2", {}, exportable.length > 0 ? "Diseños seleccionados" : "Registros"), search),
    records,
  );
  sync();
}

form.addEventListener("submit", async (e) => {
  e.preventDefault();
  const input = currentInput();
  if (!input.source.trim()) {
    showError("Cargá o pegá un programa primero.");
    return;
  }
  analyzeButton.disabled = true;
  analyzeButton.replaceChildren(h("span", { class: "spinner", "aria-hidden": "true" }), " Analizando…");
  try {
    show(input, await analyze(input));
    // En pantallas angostas el resultado queda debajo del formulario: lo traemos a la vista.
    if (window.matchMedia("(max-width: 1180px)").matches) result.scrollIntoView({ behavior: "smooth", block: "start" });
  } catch (err) {
    showError(err instanceof ApiError || err instanceof Error ? err.message : String(err));
  } finally {
    analyzeButton.disabled = false;
    analyzeButton.textContent = "Analizar";
  }
});

byId<HTMLButtonElement>("clear").addEventListener("click", () => {
  sourceArea.value = "";
  nameInput.value = "";
  state.library.clear();
  state.last = null;
  filter = "";
  renderLibrary();
  setBadge("sin detectar", "muted");
  result.replaceChildren(...emptyState.map((n) => n.cloneNode(true)));
});

// ---------- ejemplos ----------

/** Cada ejemplo carga el programa y el resto de los archivos como biblioteca. */
for (const button of document.querySelectorAll<HTMLButtonElement>("[data-sample]")) {
  button.addEventListener("click", async () => {
    try {
      const all = await samples();
      const program = all.find((s) => s.nombre === button.dataset.sample);
      if (!program) return;
      const ext = program.nombre.split(".").pop()?.toLowerCase();
      const lib = all.filter((s) => s !== program && (ext === "cbl" ? /\.cpy$/i : /\.nsl$/i).test(s.nombre));
      sourceArea.value = program.contenido;
      nameInput.value = program.nombre;
      state.library.clear();
      addLibrary(lib.map((s) => new File([s.contenido], s.nombre, { type: "text/plain" })));
      void runDetect();
      form.requestSubmit();
    } catch (e) {
      showError(e instanceof Error ? e.message : String(e));
    }
  });
}

// #ejemplo=MOVIM.cbl en la URL carga ese ejemplo al abrir la página (útil para compartir la demo).
const sampleFromHash = new URLSearchParams(location.hash.slice(1)).get("ejemplo");
if (sampleFromHash) {
  document.querySelector<HTMLButtonElement>(`[data-sample="${CSS.escape(sampleFromHash)}"]`)?.click();
}
