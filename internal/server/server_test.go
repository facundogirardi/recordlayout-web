package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	static := fstest.MapFS{
		"index.html":    {Data: []byte("<!doctype html><title>app</title>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	ts := httptest.NewServer(New(static, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(ts.Close)
	return ts
}

type part struct {
	field, filename, content string
}

func sample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../samples/files/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func post(t *testing.T, url string, parts ...part) *http.Response {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, p := range parts {
		if p.filename == "" {
			_ = mw.WriteField(p.field, p.content)
			continue
		}
		fw, err := mw.CreateFormFile(p.field, p.filename)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(fw, p.content)
	}
	_ = mw.Close()
	resp, err := http.Post(url, mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func decode(t *testing.T, resp *http.Response) Response {
	t.Helper()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	var out Response
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAnalyzeCobolWithCopybook(t *testing.T) {
	ts := newTestServer(t)
	out := decode(t, post(t, ts.URL+"/api/analyze",
		part{"programa", "MOVIM.cbl", sample(t, "MOVIM.cbl")},
		part{"biblioteca", "CLIENTE.cpy", sample(t, "CLIENTE.cpy")},
	))
	if out.Detection.Language != "cobol" || out.Document.Language != "cobol" {
		t.Fatalf("lenguaje = %q / %q", out.Detection.Language, out.Document.Language)
	}
	if out.Document.Source != "MOVIM.cbl" {
		t.Errorf("fuente = %q", out.Document.Source)
	}
	resolved := map[string]bool{}
	for _, i := range out.Document.Imports {
		resolved[i.Name] = i.Resolved
	}
	if !resolved["CLIENTE"] || resolved["TABLAS"] {
		t.Errorf("importados = %+v", out.Document.Imports)
	}
	if out.Document.Totals.Unresolved != 1 {
		t.Errorf("sin resolver = %d", out.Document.Totals.Unresolved)
	}
	if len(out.Library) != 1 || out.Library[0] != "CLIENTE.cpy" {
		t.Errorf("biblioteca = %v", out.Library)
	}
	found := false
	for _, r := range out.Document.Records {
		for _, f := range r.Fields {
			if f.Name == "WS-CLI-NUMERO" {
				found = true
			}
		}
	}
	if !found {
		t.Error("el copybook no se expandió con REPLACING (falta WS-CLI-NUMERO)")
	}
}

func TestAnalyzeNaturalPastedSource(t *testing.T) {
	ts := newTestServer(t)
	out := decode(t, post(t, ts.URL+"/api/analyze",
		part{"fuente", "", sample(t, "CLIP001.NSP")},
		part{"nombre", "", "CLIP001.NSP"},
		part{"biblioteca", "CLIL001.NSL", sample(t, "CLIL001.NSL")},
	))
	if out.Document.Language != "natural" {
		t.Fatalf("lenguaje = %q", out.Document.Language)
	}
	var lens = map[string]int{}
	for _, r := range out.Document.Records {
		lens[r.Name] = r.Length
	}
	if lens["#CLIENTE"] != 144 {
		t.Errorf("#CLIENTE = %d bytes, registros %v", lens["#CLIENTE"], lens)
	}
}

func TestAnalyzeForcedLanguage(t *testing.T) {
	ts := newTestServer(t)
	resp := post(t, ts.URL+"/api/analyze", part{"fuente", "", "hola"}, part{"lenguaje", "", "pl1"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	resp = post(t, ts.URL+"/api/analyze", part{"fuente", "", "hola mundo"})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("lenguaje no detectable: status = %d", resp.StatusCode)
	}
}

func TestAnalyzeMissingProgram(t *testing.T) {
	ts := newTestServer(t)
	resp := post(t, ts.URL+"/api/analyze", part{"lenguaje", "", "cobol"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestExportCSV(t *testing.T) {
	ts := newTestServer(t)
	resp := post(t, ts.URL+"/api/analyze",
		part{"programa", "CLIENTE.cpy", sample(t, "CLIENTE.cpy")},
		part{"formato", "", "csv"},
		part{"separador", "", ";"},
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, `CLIENTE.csv`) {
		t.Errorf("Content-Disposition = %q", cd)
	}
	b, _ := io.ReadAll(resp.Body)
	first := strings.SplitN(string(b), "\n", 2)[0]
	if !strings.HasPrefix(first, "registro;seccion;nivel;campo") {
		t.Errorf("encabezado = %q", first)
	}
}

func TestExportTotals(t *testing.T) {
	ts := newTestServer(t)
	resp := post(t, ts.URL+"/api/analyze",
		part{"programa", "CLIENTE.cpy", sample(t, "CLIENTE.cpy")},
		part{"formato", "", "totales-csv"},
	)
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "REG-CLIENTE,") || !strings.Contains(string(b), ",143,") {
		t.Errorf("totales = %s", b)
	}
}

func TestDetect(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Post(ts.URL+"/api/detect", "text/plain", strings.NewReader(sample(t, "CLIL001.NSL")))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var d struct {
		Language string `json:"lenguaje"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&d)
	if d.Language != "natural" {
		t.Errorf("lenguaje = %q", d.Language)
	}
}

func TestSamplesAndStatic(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Get(ts.URL + "/api/samples")
	if err != nil {
		t.Fatal(err)
	}
	var files []struct {
		Name string `json:"nombre"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&files)
	resp.Body.Close()
	if len(files) != 4 {
		t.Errorf("ejemplos = %d", len(files))
	}

	for path, want := range map[string]int{"/": 200, "/registros/x": 200, "/assets/app.js": 200, "/assets/nope.js": 404, "/healthz": 200, "/health": 200} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s = %d, quiero %d", path, resp.StatusCode, want)
		}
	}
}

func TestExportSelectedRecords(t *testing.T) {
	ts := newTestServer(t)
	all := decode(t, post(t, ts.URL+"/api/analyze", part{"programa", "MOVIM.cbl", sample(t, "MOVIM.cbl")}))
	if len(all.Document.Records) < 3 {
		t.Fatalf("se esperaban varios registros, hay %d", len(all.Document.Records))
	}
	want := all.Document.Records[1].Name

	resp := post(t, ts.URL+"/api/analyze",
		part{"programa", "MOVIM.cbl", sample(t, "MOVIM.cbl")},
		part{"formato", "", "documento"},
		part{"registro", "", "1"},
	)
	var doc struct {
		Records []struct {
			Name string `json:"registro"`
		} `json:"registros"`
		Totals struct {
			Records int `json:"registros"`
		} `json:"totales"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Records) != 1 || doc.Records[0].Name != want || doc.Totals.Records != 1 {
		t.Errorf("registros = %+v, totales = %d, quiero solo %s", doc.Records, doc.Totals.Records, want)
	}

	bad := post(t, ts.URL+"/api/analyze",
		part{"programa", "MOVIM.cbl", sample(t, "MOVIM.cbl")},
		part{"formato", "", "csv"},
		part{"registro", "", "99"},
	)
	if bad.StatusCode != http.StatusBadRequest {
		t.Errorf("índice fuera de rango: status = %d", bad.StatusCode)
	}
}

func TestExportSkipsDDMViews(t *testing.T) {
	ts := newTestServer(t)
	parts := []part{
		{"programa", "CLIP001.NSP", sample(t, "CLIP001.NSP")},
		{"biblioteca", "CLIL001.NSL", sample(t, "CLIL001.NSL")},
	}
	all := decode(t, post(t, ts.URL+"/api/analyze", parts...))
	view := -1
	for i, r := range all.Document.Records {
		if IsView(r) {
			view = i
		}
	}
	if view < 0 {
		t.Fatal("el ejemplo debería tener una vista DDM")
	}

	resp := post(t, ts.URL+"/api/analyze", append(parts, part{"formato", "", "documento"})...)
	var doc struct {
		Records []struct {
			Name string `json:"registro"`
		} `json:"registros"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Records) != len(all.Document.Records)-1 {
		t.Errorf("exportados = %d, quiero %d (todos menos la vista)", len(doc.Records), len(all.Document.Records)-1)
	}
	for _, r := range doc.Records {
		if r.Name == all.Document.Records[view].Name {
			t.Errorf("la vista %s no debería exportarse", r.Name)
		}
	}

	bad := post(t, ts.URL+"/api/analyze", append(parts, part{"formato", "", "csv"}, part{"registro", "", fmt.Sprint(view)})...)
	if bad.StatusCode != http.StatusBadRequest {
		t.Errorf("pedir la vista: status = %d", bad.StatusCode)
	}
}

func TestExportNaturalToCobol(t *testing.T) {
	ts := newTestServer(t)
	parts := []part{
		{"programa", "CLIP001.NSP", sample(t, "CLIP001.NSP")},
		{"biblioteca", "CLIL001.NSL", sample(t, "CLIL001.NSL")},
		{"formato", "", "cobol"},
	}
	resp := post(t, ts.URL+"/api/analyze", parts...)
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d: %s", resp.StatusCode, b)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, `CLIP001.cpy`) {
		t.Errorf("Content-Disposition = %q", cd)
	}
	b, _ := io.ReadAll(resp.Body)
	text := string(b)
	for _, want := range []string{"01  REG-SALIDA.", "05  R-SALDO PIC S9(13)V9(2) COMP-3.", "05  R-FILLER-R REDEFINES R-FILLER.", "01  CLIENTE."} {
		if !strings.Contains(text, want) {
			t.Errorf("falta %q en:\n%s", want, text)
		}
	}
	if strings.Contains(text, "VIEW") || strings.Contains(text, "01  CLIENTES.") {
		t.Errorf("la vista DDM no debía convertirse:\n%s", text)
	}

	js := post(t, ts.URL+"/api/analyze", append(parts[:2:2], part{"formato", "", "cobol-json"})...)
	var res struct {
		Copybook string   `json:"copybook"`
		Records  int      `json:"registros"`
		Warnings []string `json:"advertencias"`
	}
	if err := json.NewDecoder(js.Body).Decode(&res); err != nil || res.Copybook == "" || res.Records == 0 {
		t.Errorf("cobol-json = %+v, %v", res, err)
	}

	cob := post(t, ts.URL+"/api/analyze", part{"programa", "CLIENTE.cpy", sample(t, "CLIENTE.cpy")}, part{"formato", "", "cobol"})
	if cob.StatusCode != http.StatusBadRequest {
		t.Errorf("un fuente COBOL debía dar 400, dio %d", cob.StatusCode)
	}
}
