// Espejo de los tipos JSON de github.com/facundogirardi/recordlayout (paquetes export, layout y detect).

export type Language = "cobol" | "natural" | "desconocido";

export interface Detection {
  lenguaje: Language;
  confianza: number;
  puntaje_cobol: number;
  puntaje_natural: number;
}

export interface Row {
  nivel: number;
  campo: string;
  ruta: string;
  tipo: string;
  tipo_descripcion: string;
  formato?: string;
  uso?: string;
  desde: number;
  hasta: number;
  longitud: number;
  longitud_total: number;
  digitos?: number;
  decimales?: number;
  con_signo?: boolean;
  ocurrencias?: number;
  redefine?: string;
  linea?: number;
  nota?: string;
}

export interface TypeTotal {
  tipo: string;
  campos: number;
  bytes: number;
}

export interface Totals {
  longitud_registro: number;
  campos_elementales: number;
  grupos: number;
  redefines: number;
  campos_con_occurs: number;
  bytes_numericos: number;
  bytes_alfanumericos: number;
  por_tipo: TypeTotal[] | null;
}

export interface RecordDoc {
  registro: string;
  seccion?: string;
  longitud: number;
  totales: Totals;
  campos: Row[] | null;
}

export interface Import {
  nombre: string;
  tipo: string;
  linea: number;
  resuelto: boolean;
}

export interface GlobalTotals {
  registros: number;
  campos_elementales: number;
  grupos: number;
  bytes_totales: number;
  importados: number;
  importados_sin_resolver: number;
}

export interface LayoutDocument {
  fuente?: string;
  lenguaje: Language;
  confianza_deteccion: number;
  registros: RecordDoc[] | null;
  importados: Import[];
  totales: GlobalTotals;
  advertencias: string[];
}

export interface AnalyzeResponse {
  deteccion: Detection;
  documento: LayoutDocument;
  biblioteca: string[];
}

export interface Sample {
  nombre: string;
  contenido: string;
}

export type ExportFormat = "documento" | "csv" | "totales-csv" | "cobol";

/** Copybook COBOL generado desde un diseño Natural (formato cobol-json). */
export interface CobolResult {
  copybook: string;
  registros: number;
  advertencias: string[];
}
