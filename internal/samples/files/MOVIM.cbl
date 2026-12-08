       IDENTIFICATION DIVISION.
       PROGRAM-ID. MOVIM.
      * Lista los movimientos del día por cliente
       ENVIRONMENT DIVISION.
       INPUT-OUTPUT SECTION.
       FILE-CONTROL.
           SELECT MOVIMIENTOS ASSIGN TO MOVIN.
       DATA DIVISION.
       FILE SECTION.
       FD  MOVIMIENTOS
           RECORDING MODE IS F.
       01  REG-MOVIMIENTO.
           05 MOV-CUENTA          PIC X(12).
           05 MOV-FECHA           PIC 9(8).
           05 MOV-IMPORTE         PIC S9(9)V99 COMP-3.
           05 MOV-TIPO            PIC X.
       WORKING-STORAGE SECTION.
       01  WS-CONTADORES COMP.
           05 WS-LEIDOS           PIC 9(7).
           05 WS-GRABADOS         PIC 9(7).
       01  WS-TOTAL               PIC S9(13)V99 COMP-3 VALUE ZERO.
           COPY CLIENTE REPLACING ==CLI-== BY ==WS-CLI-==.
           COPY TABLAS.
       LINKAGE SECTION.
       01  LK-PARAMETROS.
           05 LK-FECHA-PROCESO    PIC X(8).
       PROCEDURE DIVISION USING LK-PARAMETROS.
       0000-INICIO.
           MOVE 0 TO WS-LEIDOS.
           STOP RUN.
