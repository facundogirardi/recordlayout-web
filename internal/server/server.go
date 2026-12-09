// Package server expone la API HTTP y sirve el frontend.
package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime/multipart"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/facundogirardi/recordlayout/analyze"
	"github.com/facundogirardi/recordlayout/detect"
	"github.com/facundogirardi/recordlayout/export"
	"github.com/facundogirardi/recordlayout/layout"

	"github.com/facundogirardi/recordlayout-web/internal/cobolgen"
	"github.com/facundogirardi/recordlayout-web/internal/samples"
)

// Límites de entrada: los fuentes mainframe son texto, 2 MiB por archivo alcanza de sobra.
const (
	maxRequest = 16 << 20
	maxFile    = 2 << 20
	maxFiles   = 200
)

// Response es lo que devuelve /api/analyze en formato JSON.
type Response struct {
	Detection detect.Result   `json:"deteccion"`
	Document  export.Document `json:"documento"`
	Library   []string        `json:"biblioteca"`
}

type apiError struct {
	Error string `json:"error"`
}

// New arma el handler. static es el frontend compilado (puede ser nil en tests).
func New(static fs.FS, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	// Cloud Run reserva /healthz (lo responde su frontend con 404), por eso también existe /health.
	health := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok")
	}
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("POST /api/detect", handleDetect)
	mux.HandleFunc("POST /api/analyze", handleAnalyze)
	mux.HandleFunc("GET /api/samples", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, samples.All())
	})
	if static != nil {
		mux.Handle("GET /", staticHandler(static))
	}
	return logging(log, securityHeaders(mux))
}

// handleDetect devuelve solo el lenguaje detectado; el body es el fuente en texto plano.
func handleDetect(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxFile))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "el programa supera el tamaño máximo (2 MiB)")
		return
	}
	writeJSON(w, http.StatusOK, detect.Detect(string(b)))
}

// handleAnalyze recibe un multipart con:
//
//	programa    archivo del programa (o el campo de texto "fuente")
//	nombre      nombre del programa si se envía como texto
//	biblioteca  cero o más copybooks / data areas para resolver COPY y USING
//	lenguaje    "cobol", "natural" o vacío para detectar
//	expandir    "1" para desplegar OCCURS
//	formato     json (default), csv, totales-csv, documento (solo el export.Document),
//	            cobol (copybook .cpy desde Natural, para File Manager) o cobol-json (el copybook y
//	            sus advertencias, para mostrarlo en pantalla)
//	separador   "," (default) o ";"
//	registro    cero o más índices (desde 0) de los registros a exportar; vacío = todos los
//	            exportables (las vistas DDM de Natural nunca se exportan)
func handleAnalyze(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
	if err := r.ParseMultipartForm(maxRequest); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "la solicitud supera los 16 MiB")
			return
		}
		writeError(w, http.StatusBadRequest, "se esperaba un formulario multipart: "+err.Error())
		return
	}
	defer r.MultipartForm.RemoveAll()

	name, src, err := program(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	lib := analyze.Library{}
	var names []string
	uploads := r.MultipartForm.File["biblioteca"]
	if len(uploads) > maxFiles {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("se admiten hasta %d archivos de biblioteca", maxFiles))
		return
	}
	for _, fh := range uploads {
		content, err := readUpload(fh)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		lib.Add(path.Base(fh.Filename), content)
		names = append(names, path.Base(fh.Filename))
	}

	lang := strings.ToLower(strings.TrimSpace(r.FormValue("lenguaje")))
	if lang != "" && lang != detect.COBOL && lang != detect.Natural {
		writeError(w, http.StatusBadRequest, `lenguaje inválido: usá "cobol", "natural" o dejalo vacío para detectarlo`)
		return
	}

	rep, err := analyze.Run(src, lang, lib)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	doc := export.Build(rep, export.Options{ExpandOccurs: r.FormValue("expandir") == "1", Source: name})
	// La respuesta JSON del análisis lleva todos los registros (la interfaz muestra las vistas DDM como
	// información); las descargas llevan solo los registros exportables elegidos.
	if f := r.FormValue("formato"); f != "" && f != "json" {
		if err := selectRecords(&doc, r.MultipartForm.Value["registro"]); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	sep := ','
	if r.FormValue("separador") == ";" {
		sep = ';'
	}
	base := strings.TrimSuffix(name, path.Ext(name))
	if base == "" {
		base = "diseno"
	}

	switch r.FormValue("formato") {
	case "", "json":
		if names == nil {
			names = []string{}
		}
		writeJSON(w, http.StatusOK, Response{Detection: rep.Detection, Document: doc, Library: names})
	case "documento":
		download(w, "application/json", base+".json")
		_ = export.JSON(w, doc)
	case "csv":
		var buf bytes.Buffer
		_ = export.CSV(&buf, doc, sep)
		download(w, "text/csv; charset=utf-8", base+".csv")
		_, _ = buf.WriteTo(w)
	case "totales-csv":
		var buf bytes.Buffer
		_ = export.TotalsCSV(&buf, doc, sep)
		download(w, "text/csv; charset=utf-8", base+"_totales.csv")
		_, _ = buf.WriteTo(w)
	case "cobol", "cobol-json":
		if rep.Language != detect.Natural {
			writeError(w, http.StatusBadRequest, "la conversión a COBOL es para diseños Natural: este fuente ya es COBOL")
			return
		}
		res := cobolgen.Generate(pickRecords(rep.Records, r.MultipartForm.Value["registro"]), cobolgen.Options{Source: name})
		if r.FormValue("formato") == "cobol-json" {
			writeJSON(w, http.StatusOK, res)
			return
		}
		download(w, "text/plain; charset=utf-8", base+".cpy")
		_, _ = io.WriteString(w, res.Text)
	default:
		writeError(w, http.StatusBadRequest, "formato inválido: json, documento, csv, totales-csv, cobol o cobol-json")
	}
}

func program(r *http.Request) (name, src string, err error) {
	if fhs := r.MultipartForm.File["programa"]; len(fhs) > 0 {
		src, err = readUpload(fhs[0])
		return path.Base(fhs[0].Filename), src, err
	}
	src = r.FormValue("fuente")
	if strings.TrimSpace(src) == "" {
		return "", "", errors.New("falta el programa: subí un archivo en \"programa\" o pegá el fuente en \"fuente\"")
	}
	if len(src) > maxFile {
		return "", "", errors.New("el programa supera el tamaño máximo (2 MiB)")
	}
	name = path.Base(strings.TrimSpace(r.FormValue("nombre")))
	if name == "." || name == "/" {
		name = ""
	}
	return name, src, nil
}

func readUpload(fh *multipart.FileHeader) (string, error) {
	if fh.Size > maxFile {
		return "", fmt.Errorf("%s supera el tamaño máximo (2 MiB)", fh.Filename)
	}
	f, err := fh.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return "", err
	}
	if !utf8.Valid(b) {
		// Fuentes exportados desde el mainframe suelen venir en Latin-1.
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		return string(r), nil
	}
	return string(b), nil
}

func download(w http.ResponseWriter, contentType, filename string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

// staticHandler sirve el SPA; las rutas desconocidas sin extensión devuelven index.html.
func staticHandler(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(static, p); err != nil {
			if path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
			r.URL.Path = "/"
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func logging(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if r.URL.Path == "/health" || r.URL.Path == "/healthz" {
			return
		}
		log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}

// IsView indica si el registro es una vista DDM de Natural (DEFINE DATA ... VIEW OF). Sus campos y formatos
// están en el DDM, no en el programa: no es un diseño de registro propio y no se exporta.
func IsView(rec export.RecordDoc) bool {
	return len(rec.Fields) > 0 && rec.Fields[0].Type == layout.TypeView
}

// selectRecords deja en el documento solo los registros exportables pedidos (por índice) y recalcula los
// totales. Sin índices quedan todos los exportables. Las vistas DDM nunca se exportan.
// Los importados y las advertencias se conservan: describen al programa completo.
func selectRecords(doc *export.Document, indexes []string) error {
	keep := make([]bool, len(doc.Records))
	if len(indexes) == 0 {
		for i := range keep {
			keep[i] = true
		}
	}
	for _, s := range indexes {
		i, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || i < 0 || i >= len(doc.Records) {
			return fmt.Errorf("registro inválido: %q (hay %d registros)", s, len(doc.Records))
		}
		if IsView(doc.Records[i]) {
			return fmt.Errorf("%s es una vista DDM: no se exporta como diseño de registro", doc.Records[i].Name)
		}
		keep[i] = true
	}
	selected := doc.Records[:0:0]
	for i, rec := range doc.Records {
		if keep[i] && !IsView(rec) {
			selected = append(selected, rec)
		}
	}
	doc.Records = selected
	doc.Totals.Records, doc.Totals.Fields, doc.Totals.Groups, doc.Totals.Bytes = 0, 0, 0, 0
	for _, rec := range selected {
		doc.Totals.Records++
		doc.Totals.Fields += rec.Totals.Elementary
		doc.Totals.Groups += rec.Totals.Groups
		doc.Totals.Bytes += rec.Totals.Length
	}
	return nil
}

// pickRecords devuelve los registros pedidos por índice (ya validados por selectRecords); sin índices,
// todos. Las vistas DDM las descarta el generador.
func pickRecords(all []*layout.Record, indexes []string) []*layout.Record {
	if len(indexes) == 0 {
		return all
	}
	var out []*layout.Record
	for _, s := range indexes {
		if i, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && i >= 0 && i < len(all) {
			out = append(out, all[i])
		}
	}
	return out
}
