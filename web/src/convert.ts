// Vista "Natural → COBOL": se pega una data area (o se sube un programa) y se obtiene el copybook COBOL
// para usar en herramientas que solo admiten COBOL, como IBM File Manager.
import { ApiError, cobol, download, samples, type AnalyzeInput } from "./api";
import { byId, h, readText } from "./dom";

const NATURAL_DEFINE = /^\s*DEFINE\s+DATA\b/im;

/**
 * Un diseño pegado suelto ("1 #CLIENTE / 2 #NUMERO (N10)…") no es un fuente Natural completo:
 * se envuelve en DEFINE DATA LOCAL … END-DEFINE para que el parser lo tome como data area.
 */
export function asDataArea(src: string): string {
  if (NATURAL_DEFINE.test(src)) return src;
  return `DEFINE DATA LOCAL\n${src.replace(/\s+$/, "")}\nEND-DEFINE\n`;
}

export function setupConvert(): void {
  const views = { analizar: byId<HTMLElement>("view-analizar"), convertir: byId<HTMLElement>("view-convertir") };
  const tabs = [...document.querySelectorAll<HTMLButtonElement>("[data-mode]")];
  const setMode = (mode: "analizar" | "convertir") => {
    for (const t of tabs) {
      const on = t.dataset.mode === mode;
      t.classList.toggle("active", on);
      t.setAttribute("aria-selected", String(on));
    }
    views.analizar.hidden = mode !== "analizar";
    views.convertir.hidden = mode !== "convertir";
    history.replaceState(null, "", mode === "convertir" ? "#convertir" : location.pathname);
  };
  for (const t of tabs) t.addEventListener("click", () => setMode(t.dataset.mode === "convertir" ? "convertir" : "analizar"));
  if (location.hash === "#convertir") setMode("convertir");

  const form = byId<HTMLFormElement>("cv-form");
  const fileInput = byId<HTMLInputElement>("cv-file");
  const drop = byId<HTMLDivElement>("cv-drop");
  const source = byId<HTMLTextAreaElement>("cv-source");
  const name = byId<HTMLInputElement>("cv-name");
  const libInput = byId<HTMLInputElement>("cv-library");
  const libList = byId<HTMLUListElement>("cv-library-list");
  const go = byId<HTMLButtonElement>("cv-go");
  const result = byId<HTMLDivElement>("cv-result");
  const empty = [...result.childNodes].map((n) => n.cloneNode(true));
  const library = new Map<string, File>();

  const renderLib = () =>
    libList.replaceChildren(
      ...[...library.values()].map((f) => {
        const x = h("button", { type: "button", class: "chip-x", "aria-label": `Quitar ${f.name}` }, "×");
        x.addEventListener("click", () => {
          library.delete(f.name);
          renderLib();
        });
        return h("li", { class: "chip" }, f.name, x);
      }),
    );
  const addLib = (files: File[]) => {
    for (const f of files) library.set(f.name, f);
    renderLib();
  };
  const loadFiles = async (files: File[]) => {
    const [first, ...rest] = files;
    if (!first) return;
    source.value = await readText(first);
    name.value = first.name.replace(/\.[^.]+$/, "");
    addLib(rest);
  };

  fileInput.addEventListener("change", () => {
    void loadFiles([...(fileInput.files ?? [])]);
    fileInput.value = "";
  });
  drop.addEventListener("dragover", (e) => {
    e.preventDefault();
    drop.classList.add("over");
  });
  drop.addEventListener("dragleave", () => drop.classList.remove("over"));
  drop.addEventListener("drop", (e) => {
    e.preventDefault();
    drop.classList.remove("over");
    void loadFiles([...(e.dataTransfer?.files ?? [])]);
  });
  libInput.addEventListener("change", () => {
    addLib([...(libInput.files ?? [])]);
    libInput.value = "";
  });

  const fail = (msg: string) =>
    result.replaceChildren(h("div", { class: "error", role: "alert" }, h("strong", {}, "No se pudo convertir. "), msg));

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!source.value.trim()) return fail("Pegá un diseño Natural o subí una data area / programa.");
    const base = name.value.trim() || "COPY";
    const input: AnalyzeInput = {
      program: null,
      source: asDataArea(source.value),
      name: /\.[a-z0-9]+$/i.test(base) ? base : `${base}.nsl`,
      library: [...library.values()],
      language: "natural",
      expand: false,
    };
    go.disabled = true;
    go.replaceChildren(h("span", { class: "spinner", "aria-hidden": "true" }), " Convirtiendo…");
    try {
      const out = await cobol(input);
      const copy = h("button", { type: "button" }, "Copiar");
      copy.addEventListener("click", async () => {
        await navigator.clipboard.writeText(out.copybook);
        copy.textContent = "Copiado ✓";
        setTimeout(() => (copy.textContent = "Copiar"), 1500);
      });
      const dl = h("button", { type: "button", class: "primary" }, "Descargar .cpy");
      dl.addEventListener("click", () => {
        download(input, "cobol", ",").catch((err: unknown) => fail(err instanceof Error ? err.message : String(err)));
      });
      const lines = out.copybook.split("\n").length - 1;
      const parts: Node[] = [
        h(
          "div",
          { class: "result-head fade-in row-between" },
          h("h2", {}, "Copybook COBOL ", h("span", { class: "badge accent" }, `${out.registros} ${out.registros === 1 ? "registro" : "registros"} · ${lines} líneas`)),
          h("div", { class: "actions" }, copy, dl),
        ),
      ];
      if (out.advertencias.length) parts.push(h("ul", { class: "cobol-warn" }, ...out.advertencias.map((w) => h("li", {}, w))));
      parts.push(h("pre", { class: "cobol-pre tall" }, out.copybook));
      result.replaceChildren(...parts);
      if (window.matchMedia("(max-width: 1180px)").matches) result.scrollIntoView({ behavior: "smooth", block: "start" });
    } catch (err) {
      fail(err instanceof ApiError || err instanceof Error ? err.message : String(err));
    } finally {
      go.disabled = false;
      go.textContent = "Convertir a COBOL";
    }
  });

  byId<HTMLButtonElement>("cv-clear").addEventListener("click", () => {
    source.value = "";
    name.value = "";
    library.clear();
    renderLib();
    result.replaceChildren(...empty.map((n) => n.cloneNode(true)));
  });

  byId<HTMLButtonElement>("cv-sample").addEventListener("click", async () => {
    try {
      const s = (await samples()).find((x) => x.nombre === "CLIL001.NSL");
      if (!s) return;
      source.value = s.contenido;
      name.value = "CLIL001";
      library.clear();
      renderLib();
      form.requestSubmit();
    } catch (err) {
      fail(err instanceof Error ? err.message : String(err));
    }
  });
}
