import type { AnalyzeResponse, CobolResult, Detection, ExportFormat, Sample } from "./types";

export interface AnalyzeInput {
  program: File | null;
  source: string;
  name: string;
  library: File[];
  language: string;
  expand: boolean;
}

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message);
  }
}

function formData(input: AnalyzeInput): FormData {
  const fd = new FormData();
  if (input.program) {
    fd.append("programa", input.program, input.program.name);
  } else {
    fd.append("fuente", input.source);
    fd.append("nombre", input.name);
  }
  for (const f of input.library) fd.append("biblioteca", f, f.name);
  if (input.language) fd.append("lenguaje", input.language);
  if (input.expand) fd.append("expandir", "1");
  return fd;
}

async function check(resp: Response): Promise<Response> {
  if (resp.ok) return resp;
  let message = `${resp.status} ${resp.statusText}`;
  try {
    const body = (await resp.json()) as { error?: string };
    if (body.error) message = body.error;
  } catch {
    // respuesta sin JSON: queda el status
  }
  throw new ApiError(message, resp.status);
}

export async function analyze(input: AnalyzeInput, signal?: AbortSignal): Promise<AnalyzeResponse> {
  const resp = await check(await fetch("/api/analyze", { method: "POST", body: formData(input), signal }));
  return (await resp.json()) as AnalyzeResponse;
}

export async function detect(source: string, signal?: AbortSignal): Promise<Detection> {
  const resp = await check(
    await fetch("/api/detect", {
      method: "POST",
      headers: { "Content-Type": "text/plain; charset=utf-8" },
      body: source,
      signal,
    }),
  );
  return (await resp.json()) as Detection;
}

export async function samples(): Promise<Sample[]> {
  const resp = await check(await fetch("/api/samples"));
  return (await resp.json()) as Sample[];
}

/** Pide el archivo al servidor y dispara la descarga en el navegador. */
export async function download(
  input: AnalyzeInput,
  format: ExportFormat,
  separator: string,
  records: number[] = [], // índices a exportar; vacío = todos
): Promise<void> {
  const fd = formData(input);
  for (const i of records) fd.append("registro", String(i));
  fd.append("formato", format);
  fd.append("separador", separator);
  const resp = await check(await fetch("/api/analyze", { method: "POST", body: fd }));
  const blob = await resp.blob();
  const filename = /filename="([^"]+)"/.exec(resp.headers.get("Content-Disposition") ?? "")?.[1] ?? "diseno";
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Convierte los diseños Natural elegidos en un copybook COBOL (para IBM File Manager). */
export async function cobol(input: AnalyzeInput, records: number[] = []): Promise<CobolResult> {
  const fd = formData(input);
  for (const i of records) fd.append("registro", String(i));
  fd.append("formato", "cobol-json");
  const resp = await check(await fetch("/api/analyze", { method: "POST", body: fd }));
  return (await resp.json()) as CobolResult;
}
