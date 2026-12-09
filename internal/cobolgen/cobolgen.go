// Package cobolgen convierte diseños de registro de Natural (Software AG) en copybooks COBOL,
// para leer los archivos con herramientas que solo aceptan COBOL (por ejemplo IBM File Manager).
//
// La conversión respeta byte a byte las posiciones calculadas por recordlayout:
//
//	Natural        COBOL
//	A n            PIC X(n)
//	U n            PIC N(n) USAGE NATIONAL
//	N i.d          PIC S9(i)V9(d)            (zoned, signo en la última zona)
//	P i.d          PIC S9(i)V9(d) COMP-3
//	I2 / I4 / I8   PIC S9(4) / S9(9) / S9(18) COMP-5
//	I1, B n, C     PIC X(n)                  (COBOL no tiene binario de 1 byte)
//	F4 / F8        COMP-1 / COMP-2
//	L              PIC X                     (X'02' verdadero, X'00' falso)
//	D              PIC S9(7) COMP-3          (P6 interno: días desde 01/01/0000)
//	T              PIC S9(13) COMP-3         (P12 interno: décimas de segundo)
//	(1:n)          OCCURS n TIMES            (varias dimensiones: el producto)
//	REDEFINE X     X-R REDEFINES X
//
// Los nombres se adaptan a COBOL: sin "#", "_" ni otros caracteres no válidos, hasta 30
// caracteres, sin palabras reservadas y sin repetidos dentro del registro.
package cobolgen

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/facundogirardi/recordlayout/layout"
)

// Options controla la salida.
type Options struct {
	Source string // nombre del fuente, para el comentario de cabecera
}

// Result es el copybook y lo que conviene revisar a mano.
type Result struct {
	Text     string   `json:"copybook"`
	Records  int      `json:"registros"`
	Warnings []string `json:"advertencias"`
}

// Generate arma un copybook con un 01 por registro. Las vistas DDM no se convierten (sus formatos
// están en el DDM, no en el programa). Varios 01 en el mismo copybook son, para File Manager,
// distintos diseños del mismo archivo.
func Generate(records []*layout.Record, opt Options) Result {
	g := &gen{tops: map[string]int{}}
	src := opt.Source
	if src == "" {
		src = "fuente Natural"
	}
	g.comment(fmt.Sprintf("Copybook generado desde %s", src))
	g.comment("Conversión Natural -> COBOL para File Manager")
	for _, r := range records {
		if isView(r) {
			g.warnf("%s: es una vista DDM, no se convierte (los formatos están en el DDM)", r.Name)
			continue
		}
		g.record(r)
	}
	if g.records == 0 {
		g.warnf("no hay diseños para convertir")
	}
	if g.warnings == nil {
		g.warnings = []string{}
	}
	return Result{Text: g.b.String(), Records: g.records, Warnings: g.warnings}
}

func isView(r *layout.Record) bool {
	return len(r.Root.Children) > 0 && r.Root.Children[0].Type == layout.TypeView
}

type gen struct {
	b        strings.Builder
	warnings []string
	records  int
	used     map[string]int    // nombres ya usados en el registro actual
	cobolOf  map[string]string // nombre Natural -> nombre COBOL, para los REDEFINES
	rec      string
	tops     map[string]int // nombres de los 01: únicos en todo el copybook
}

func (g *gen) warnf(format string, args ...any) {
	g.warnings = append(g.warnings, fmt.Sprintf(format, args...))
}

// comment escribe un comentario en la columna 7, cortado para no pasar la 72.
func (g *gen) comment(text string) {
	for _, line := range wrap(text, 64) {
		g.b.WriteString("      *" + line + "\n")
	}
}

func (g *gen) record(r *layout.Record) {
	g.records++
	g.used = map[string]int{}
	g.cobolOf = map[string]string{}
	g.rec = r.Name
	g.b.WriteString("      *\n")
	g.comment(fmt.Sprintf(" %s - longitud %d bytes", r.Name, r.Length()))
	children := r.Root.Children
	// Natural define el registro como un grupo de nivel 1: ese grupo es el 01.
	if len(children) == 1 && children[0].IsGroup() && children[0].Occurs <= 1 {
		top := children[0]
		if top.Note != "" && strings.HasPrefix(top.Note, "redefine ") {
			g.comment(" " + top.Note + ": diseño alternativo del mismo área")
		}
		suffix := ""
		if strings.HasPrefix(strings.ToUpper(top.Name), "REDEFINE ") {
			suffix = "-R"
		}
		g.emit(1, g.top(top.Name, suffix), nil)
		for _, c := range top.Children {
			g.field(c, 1)
		}
		return
	}
	// Variables sueltas de nivel 1 (o un grupo con OCCURS): se agrupan bajo un 01 nuevo.
	g.emit(1, g.top(r.Name, ""), nil)
	for _, c := range children {
		g.field(c, 1)
	}
}

// field escribe un campo (y sus hijos) con el nivel que corresponde a la profundidad.
func (g *gen) field(f *layout.Field, depth int) {
	level := depth * 5
	if level > 49 {
		g.warnf("%s: anidamiento demasiado profundo para COBOL (nivel %d); se usa 49", f.Name, level)
		level = 49
	}
	var clauses []string
	name := ""
	if f.Redefines != "" {
		name = g.name(f.Redefines, "-R")
		clauses = append(clauses, "REDEFINES", g.ref(f.Redefines))
	} else {
		name = g.name(f.Name, "")
	}

	if f.IsGroup() {
		if f.Occurs > 1 {
			clauses = append(clauses, "OCCURS", fmt.Sprint(f.Occurs), "TIMES")
		}
		g.note(f)
		g.emit(level, name, clauses)
		for _, c := range f.Children {
			g.field(c, depth+1)
		}
		return
	}

	pic, ok := g.picture(f)
	if !ok {
		g.comment(fmt.Sprintf(" %s (%s): %s - se omite", f.Name, f.Format, orDefault(f.Note, "formato sin equivalente")))
		g.warnf("%s.%s (%s): no tiene longitud fija y se omitió; revisá las posiciones siguientes", g.rec, f.Name, f.Format)
		return
	}
	clauses = append(clauses, pic...)
	if f.Occurs > 1 {
		clauses = append(clauses, "OCCURS", fmt.Sprint(f.Occurs), "TIMES")
	}
	g.note(f)
	g.emit(level, name, clauses)
}

// note deja como comentario lo que no se ve en el PIC: el formato Natural original y avisos.
func (g *gen) note(f *layout.Field) {
	var parts []string
	switch f.Type {
	case layout.TypeDate:
		parts = append(parts, "fecha Natural (D): días desde 01/01/0000")
	case layout.TypeTime:
		parts = append(parts, "hora Natural (T): décimas de segundo desde 01/01/0000")
	case layout.TypeLogical:
		parts = append(parts, "lógico (L): X'02' verdadero, X'00' falso")
	case layout.TypeInteger:
		if f.Size == 1 {
			parts = append(parts, "I1: entero binario de 1 byte")
		}
	}
	if strings.Contains(f.Format, ",") {
		parts = append(parts, "arreglo de varias dimensiones "+f.Format+": se declara como un solo OCCURS")
	}
	if len(parts) > 0 {
		g.comment(" " + f.Name + ": " + strings.Join(parts, "; "))
	}
}

// picture devuelve PIC + USAGE para un campo elemental. false si no tiene longitud fija.
func (g *gen) picture(f *layout.Field) ([]string, bool) {
	if f.Size <= 0 {
		return nil, false
	}
	switch f.Type {
	case layout.TypeAlphanumeric, layout.TypeAlphabetic, layout.TypeBinary, layout.TypeControl, layout.TypeLogical:
		return []string{"PIC", x(f.Size)}, true
	case layout.TypeUnicode, layout.TypeNational:
		return []string{"PIC", fmt.Sprintf("N(%d)", f.Size/2), "USAGE", "NATIONAL"}, true
	case layout.TypeZoned:
		g.digits(f)
		return []string{"PIC", num(f.Digits, f.Decimals)}, true
	case layout.TypePacked:
		g.digits(f)
		return []string{"PIC", num(f.Digits, f.Decimals), "COMP-3"}, true
	case layout.TypeInteger:
		switch f.Size {
		case 2:
			return []string{"PIC", "S9(4)", "COMP-5"}, true
		case 4:
			return []string{"PIC", "S9(9)", "COMP-5"}, true
		case 8:
			return []string{"PIC", "S9(18)", "COMP-5"}, true
		}
		return []string{"PIC", x(f.Size)}, true
	case layout.TypeFloat:
		if f.Size == 4 {
			return []string{"COMP-1"}, true
		}
		if f.Size == 8 {
			return []string{"COMP-2"}, true
		}
		return []string{"PIC", x(f.Size)}, true
	case layout.TypeDate:
		return []string{"PIC", "S9(7)", "COMP-3"}, true
	case layout.TypeTime:
		return []string{"PIC", "S9(13)", "COMP-3"}, true
	}
	// Tipo desconocido pero con tamaño: se reserva el espacio para no correr las posiciones.
	g.warnf("%s.%s: tipo %q sin equivalente COBOL; se declara PIC X(%d)", g.rec, f.Name, f.Type, f.Size)
	return []string{"PIC", x(f.Size)}, true
}

func (g *gen) digits(f *layout.Field) {
	if f.Digits > 18 {
		g.warnf("%s.%s: %d dígitos; COBOL necesita ARITH(EXTEND) para más de 18 (File Manager lo admite)", g.rec, f.Name, f.Digits)
	}
}

func x(n int) string {
	if n == 1 {
		return "X"
	}
	return fmt.Sprintf("X(%d)", n)
}

// num arma S9(i)V9(d). Natural guarda el signo en la zona del último dígito, como S9 DISPLAY.
func num(digits, decimals int) string {
	ints := digits - decimals
	s := "S"
	if ints > 0 {
		s += fmt.Sprintf("9(%d)", ints)
	}
	if decimals > 0 {
		s += fmt.Sprintf("V9(%d)", decimals)
	}
	return s
}

// emit escribe una entrada de datos en formato fijo: 01 en el área A (col. 8), el resto en el área B
// con sangría por nivel; si no entra en la columna 72, las cláusulas siguen en otra línea.
func (g *gen) emit(level int, name string, clauses []string) {
	indent := 7
	if level > 1 {
		indent = 11 + (level/5-1)*3
		if indent > 30 {
			indent = 30
		}
	}
	line := strings.Repeat(" ", indent) + fmt.Sprintf("%02d  %s", level, name)
	cont := strings.Repeat(" ", indent+4)
	tokens := append(clauses[:len(clauses):len(clauses)], ".")
	for i, t := range tokens {
		sep := " "
		if t == "." {
			sep = ""
		}
		if len(line)+len(sep)+len(t) > 72 && i > 0 {
			g.b.WriteString(line + "\n")
			line = cont + t
			continue
		}
		line += sep + t
	}
	g.b.WriteString(line + "\n")
}

var invalid = regexp.MustCompile(`[^A-Z0-9-]+`)

// reserved son las palabras reservadas que más chocan con nombres de campos Natural.
var reserved = map[string]bool{
	"ACCEPT": true, "ADD": true, "ADDRESS": true, "ALL": true, "AND": true, "BY": true, "CALL": true,
	"CODE": true, "COMPUTE": true, "COPY": true, "COUNT": true, "DATA": true, "DATE": true, "DAY": true,
	"DELETE": true, "DISPLAY": true, "DIVIDE": true, "END": true, "ERROR": true, "EXIT": true, "FILE": true,
	"FILLER": true, "FIRST": true, "FROM": true, "GROUP": true, "IF": true, "IN": true, "INDEX": true,
	"INPUT": true, "KEY": true, "LABEL": true, "LAST": true, "LENGTH": true, "LIMIT": true, "LINE": true,
	"LINES": true, "MODE": true, "MOVE": true, "NEXT": true, "NOT": true, "NUMBER": true, "OF": true,
	"OR": true, "ORDER": true, "OUTPUT": true, "PAGE": true, "POSITION": true, "PRINT": true,
	"RECORD": true, "REFERENCE": true, "REMAINDER": true, "REPLACE": true, "REPORT": true, "RESERVE": true,
	"RETURN": true, "SEARCH": true, "SECTION": true, "SELECT": true, "SIGN": true, "SIZE": true,
	"SORT": true, "SOURCE": true, "START": true, "STATUS": true, "STOP": true, "SUM": true, "TABLE": true,
	"TERMINAL": true, "TEXT": true, "TIME": true, "TIMES": true, "TITLE": true, "TO": true,
	"TYPE": true, "UNIT": true, "UNTIL": true, "UP": true, "USAGE": true, "VALUE": true, "VALUES": true,
	"WHEN": true, "WITH": true, "WORDS": true, "WRITE": true, "ZERO": true,
}

// clean convierte un nombre Natural en un nombre COBOL válido (sin controlar repetidos).
func clean(natural string) string {
	n := strings.ToUpper(strings.TrimSpace(natural))
	n = strings.TrimPrefix(n, "REDEFINE ")
	n = invalid.ReplaceAllString(n, "-")
	for strings.Contains(n, "--") {
		n = strings.ReplaceAll(n, "--", "-")
	}
	n = strings.Trim(n, "-")
	if n == "" || strings.Trim(n, "0123456789-") == "" {
		n = "CAMPO-" + n
		n = strings.Trim(n, "-")
	}
	if reserved[n] {
		n += "-F"
	}
	return n
}

// name devuelve un nombre válido y único dentro del registro; suffix se agrega antes de recortar.
func (g *gen) name(natural, suffix string) string {
	base := clean(natural)
	cut := func(s, suf string) string {
		if len(s)+len(suf) > 30 {
			s = strings.TrimRight(s[:30-len(suf)], "-")
		}
		return s + suf
	}
	n := cut(base, suffix)
	if c := g.used[n]; c > 0 {
		for i := c + 1; ; i++ {
			cand := cut(base, fmt.Sprintf("%s-%d", suffix, i))
			if g.used[cand] == 0 {
				g.used[n] = i
				n = cand
				break
			}
		}
	}
	g.used[n]++
	if key := strings.ToUpper(strings.TrimSpace(natural)); suffix == "" && g.cobolOf[key] == "" {
		g.cobolOf[key] = n
	}
	return n
}

// top da nombre a un 01: único entre todos los registros del copybook.
func (g *gen) top(natural, suffix string) string {
	saved := g.used
	g.used = g.tops
	n := g.name(natural, suffix)
	g.used = saved
	g.used[n]++
	return n
}

// ref es el nombre COBOL con que se escribió el campo redefinido.
func (g *gen) ref(natural string) string {
	if n := g.cobolOf[strings.ToUpper(strings.TrimSpace(natural))]; n != "" {
		return n
	}
	n := clean(natural)
	if len(n) > 30 {
		n = strings.TrimRight(n[:30], "-")
	}
	return n
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// wrap corta en palabras; cuenta caracteres (no bytes) porque en el mainframe cada uno ocupa una columna.
func wrap(text string, width int) []string {
	var lines []string
	r := []rune(text)
	for len(r) > width {
		cut := width
		for i := width; i > 0; i-- {
			if r[i] == 32 {
				cut = i
				break
			}
		}
		lines = append(lines, string(r[:cut]))
		rest := strings.TrimLeft(string(r[cut:]), " ")
		r = []rune(" " + rest)
	}
	return append(lines, string(r))
}
