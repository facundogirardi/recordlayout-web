package cobolgen

import (
	"strings"
	"testing"

	"github.com/facundogirardi/recordlayout/analyze"
)

const lda = `DEFINE DATA LOCAL
1 #CLIENTE
  2 #NUMERO          (N10)
  2 #NOMBRE          (A30)
  2 #SALDO           (P11.2)
  2 #FECHA-ALTA      (D)
  2 #ACTIVO          (L)
  2 #CUENTAS         (1:5)
    3 #CTA-NRO       (A12)
    3 #CTA-TIPO      (A1)
  2 #ULT-MOVIM       (N7.2/1:3)
  2 #CONTADOR        (I4)
  2 #DATE            (A8)
  2 REDEFINE #DATE
    3 #ANIO          (N4)
    3 #RESTO         (A4)
  2 #TEXTO           (A) DYNAMIC
1 REDEFINE #CLIENTE
  2 #CLAVE           (A10)
1 #SUELTA (A5)
END-DEFINE
`

func generate(t *testing.T, src string) Result {
	t.Helper()
	rep, err := analyze.Run(src, "natural", analyze.Library{})
	if err != nil {
		t.Fatal(err)
	}
	return Generate(rep.Records, Options{Source: "TEST.NSL"})
}

func TestConversion(t *testing.T) {
	res := generate(t, lda)
	t.Log("\n" + res.Text)
	for _, want := range []string{
		"       01  CLIENTE.",
		"           05  NUMERO PIC S9(10).",
		"           05  NOMBRE PIC X(30).",
		"           05  SALDO PIC S9(11)V9(2) COMP-3.",
		"           05  FECHA-ALTA PIC S9(7) COMP-3.",
		"           05  ACTIVO PIC X.",
		"           05  CUENTAS OCCURS 5 TIMES.",
		"              10  CTA-NRO PIC X(12).",
		"           05  ULT-MOVIM PIC S9(7)V9(2) OCCURS 3 TIMES.",
		"           05  CONTADOR PIC S9(9) COMP-5.",
		"           05  DATE-F PIC X(8).",
		"           05  DATE-F-R REDEFINES DATE-F.",
		"              10  ANIO PIC S9(4).",
		"       01  CLIENTE-R.",
		"           05  CLAVE PIC X(10).",
		"       01  VARIABLES-LOCAL.",
		"           05  SUELTA PIC X(5).",
	} {
		if !strings.Contains(res.Text, want+"\n") {
			t.Errorf("falta %q", want)
		}
	}
	if res.Records != 3 {
		t.Errorf("registros = %d, quería 3", res.Records)
	}
	if len(res.Warnings) == 0 || !strings.Contains(strings.Join(res.Warnings, "\n"), "TEXTO") {
		t.Errorf("faltó la advertencia del campo DYNAMIC: %v", res.Warnings)
	}
	for i, line := range strings.Split(res.Text, "\n") {
		if n := len([]rune(line)); n > 72 {
			t.Errorf("línea %d pasa la columna 72 (%d): %q", i+1, n, line)
		}
	}
}

func TestLongNamesWrap(t *testing.T) {
	res := generate(t, `DEFINE DATA LOCAL
1 #GRUPO
  2 #UN-NOMBRE-DE-CAMPO-MUY-LARGO-QUE-NO-ENTRA-EN-COBOL (P17.2/1:10)
  2 #UN-NOMBRE-DE-CAMPO-MUY-LARGO-QUE-NO-ENTRA-EN-OTRO  (A1)
END-DEFINE
`)
	t.Log("\n" + res.Text)
	if !strings.Contains(res.Text, "UN-NOMBRE-DE-CAMPO-MUY-LARGO-Q ") || !strings.Contains(res.Text, "UN-NOMBRE-DE-CAMPO-MUY-LARGO-2 ") {
		t.Errorf("nombres largos mal recortados o repetidos")
	}
	for _, line := range strings.Split(res.Text, "\n") {
		if len([]rune(line)) > 72 {
			t.Errorf("línea larga: %q", line)
		}
	}
}

func TestViewsSkipped(t *testing.T) {
	res := generate(t, `DEFINE DATA LOCAL
1 EMP VIEW OF EMPLOYEES
  2 NAME
END-DEFINE
`)
	if res.Records != 0 || len(res.Warnings) == 0 {
		t.Errorf("la vista no debía convertirse: %+v", res)
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{"#A_B": "A-B", "#1": "CAMPO-1", "+GLOBAL": "GLOBAL", "#KEY": "KEY-F", "##X--Y#": "X-Y"} {
		if got := clean(in); got != want {
			t.Errorf("clean(%q) = %q, quería %q", in, got, want)
		}
	}
}
