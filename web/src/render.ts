import { fmt, h } from "./dom";
import type { AnalyzeResponse, Import, RecordDoc, Row } from "./types";

const languageNames: Record<string, string> = {
  cobol: "COBOL",
  natural: "Natural",
  desconocido: "desconocido",
};

export function languageName(lang: string): string {
  return languageNames[lang] ?? lang;
}

export function percent(n: number): string {
  return `${Math.round(n * 100)} %`;
}

function stat(label: string, value: string | number, tone = ""): HTMLElement {
  return h("div", { class: `stat ${tone}` }, h("span", { class: "value" }, value), h("span", { class: "label" }, label));
}

function summary(res: AnalyzeResponse): HTMLElement {
  const doc = res.documento;
  const t = doc.totales;
  return h(
    "div",
    { class: "stats" },
    stat("lenguaje", languageName(doc.lenguaje)),
    stat("confianza", percent(res.deteccion.confianza)),
    stat("registros", t.registros),
    stat("campos", fmt.format(t.campos_elementales)),
    stat("bytes", fmt.format(t.bytes_totales)),
    stat("sin resolver", t.importados_sin_resolver, t.importados_sin_resolver > 0 ? "warn" : "ok"),
  );
}

function imports(list: Import[]): HTMLElement | null {
  if (list.length === 0) return null;
  const missing = list.filter((i) => !i.resuelto);
  return h(
    "section",
    { class: "block" },
    h("h2", {}, "Diseños importados"),
    h(
      "ul",
      { class: "imports" },
      ...list.map((i) =>
        h(
          "li",
          { class: i.resuelto ? "ok" : "warn" },
          h("strong", {}, i.nombre),
          h("span", { class: "muted" }, ` ${i.tipo} · línea ${i.linea}`),
          h("span", { class: "badge" }, i.resuelto ? "resuelto" : "falta"),
        ),
      ),
    ),
    missing.length > 0 &&
      h(
        "p",
        { class: "hint" },
        `Subí ${missing.map((i) => i.nombre).join(", ")} en "Biblioteca" y volvé a analizar para incluir esos campos.`,
      ),
  );
}

function warnings(list: string[]): HTMLElement | null {
  if (list.length === 0) return null;
  return h(
    "details",
    { class: "block warnings" },
    h("summary", {}, `Advertencias (${list.length})`),
    h("ul", {}, ...list.map((w) => h("li", {}, w))),
  );
}

function detail(f: Row): string {
  const parts: string[] = [];
  if (f.digitos) parts.push(`${f.digitos} díg.`);
  if (f.decimales) parts.push(`${f.decimales} dec.`);
  if (f.con_signo) parts.push("con signo");
  if (f.ocurrencias) parts.push(`× ${f.ocurrencias}`);
  if (f.redefine) parts.push(`redefine ${f.redefine}`);
  return parts.join(" · ");
}

function fieldRow(f: Row, depth: number): HTMLTableRowElement {
  const isGroup = f.tipo === "grupo" || f.tipo === "vista";
  const name = h("td", { class: "name", title: f.ruta }, f.campo);
  name.style.setProperty("--depth", String(depth));
  return h(
    "tr",
    { class: [isGroup ? "group" : "", f.redefine ? "redefine" : ""].join(" ").trim() || undefined },
    h("td", { class: "num" }, f.nivel),
    name,
    h("td", {}, h("span", { class: `type t-${f.tipo}`, title: f.tipo_descripcion }, f.tipo)),
    h("td", { class: "mono" }, [f.formato, f.uso].filter(Boolean).join(" ")),
    h("td", { class: "num" }, f.desde),
    h("td", { class: "num" }, f.hasta),
    h("td", { class: "num" }, f.longitud),
    h("td", { class: "num" }, f.longitud_total !== f.longitud ? f.longitud_total : ""),
    h("td", { class: "muted" }, detail(f), f.nota ? h("span", { class: "nota" }, f.nota) : null),
  );
}

/** Profundidad visual según la ruta (a.b.c → 2), independiente de la numeración de niveles. */
function depthOf(f: Row): number {
  return f.ruta.split(".").length - 1;
}

function record(r: RecordDoc, filter: string): HTMLElement | null {
  const fields = r.campos ?? [];
  const shown = filter ? fields.filter((f) => f.ruta.toLowerCase().includes(filter)) : fields;
  if (filter && shown.length === 0 && !r.registro.toLowerCase().includes(filter)) return null;
  const t = r.totales;
  const byType = (t.por_tipo ?? []).map((x) => `${x.tipo}: ${x.campos} campos / ${fmt.format(x.bytes)} B`).join(" · ");
  return h(
    "details",
    { class: "record", open: true },
    h(
      "summary",
      {},
      h("span", { class: "rec-name" }, r.registro),
      r.seccion ? h("span", { class: "badge muted" }, r.seccion) : null,
      h("span", { class: "rec-len" }, `${fmt.format(r.longitud)} bytes`),
    ),
    h(
      "p",
      { class: "totals" },
      `${t.campos_elementales} campos elementales · ${t.grupos} grupos · ${t.redefines} redefines · ` +
        `${t.campos_con_occurs} con occurs · numéricos ${fmt.format(t.bytes_numericos)} B · ` +
        `alfanuméricos ${fmt.format(t.bytes_alfanumericos)} B`,
    ),
    byType ? h("p", { class: "totals muted" }, byType) : null,
    h(
      "div",
      { class: "table-wrap" },
      h(
        "table",
        {},
        h(
          "thead",
          {},
          h(
            "tr",
            {},
            ...["Nivel", "Campo", "Tipo", "Formato", "Desde", "Hasta", "Long.", "Total", "Detalle"].map((c) =>
              h("th", { scope: "col" }, c),
            ),
          ),
        ),
        h("tbody", {}, ...shown.map((f) => fieldRow(f, depthOf(f)))),
      ),
    ),
  );
}

/** Una vista DDM de Natural: sus campos están en el DDM, no es un diseño propio y no se exporta. */
export function isView(r: RecordDoc): boolean {
  return r.campos?.[0]?.tipo === "vista";
}

/** Con selected, muestra solo esos registros (índices); sin selected, todos. */
export function renderRecords(res: AnalyzeResponse, filter: string, selected?: Set<number>): HTMLElement[] {
  const f = filter.trim().toLowerCase();
  const out = (res.documento.registros ?? [])
    .map((r, i) => (selected && !selected.has(i) ? null : record(r, f)))
    .filter((x): x is HTMLElement => x !== null);
  if (out.length === 0) {
    const msg = f
      ? `Ningún campo coincide con "${filter}".`
      : selected
        ? "No hay diseños seleccionados: marcá al menos uno arriba para verlo acá."
        : "No hay registros.";
    out.push(h("p", { class: "muted" }, msg));
  }
  return out;
}

export function renderHeader(res: AnalyzeResponse): HTMLElement[] {
  return [summary(res), imports(res.documento.importados), warnings(res.documento.advertencias)].filter(
    (x): x is HTMLElement => x !== null,
  );
}
