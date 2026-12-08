# recordlayout-web

[![ci](https://github.com/facundogirardi/recordlayout-web/actions/workflows/ci.yml/badge.svg)](https://github.com/facundogirardi/recordlayout-web/actions/workflows/ci.yml)

Aplicación web para documentar **diseños de registro** de programas mainframe. Subís un programa **COBOL** o
**Natural (Software AG)**. La aplicación:

1. **detecta el lenguaje** y muestra la confianza;
2. encuentra los diseños **propios** (FD, WORKING-STORAGE, LINKAGE, DEFINE DATA) y los **importados**
   (`COPY … REPLACING`, `LOCAL/PARAMETER/GLOBAL USING`);
3. te avisa qué copybooks o data areas faltan, para que los subas;
4. muestra cada campo con nivel, tipo, formato, **desde/hasta**, longitud y totales por registro;
5. exporta a **JSON**, **CSV de campos** y **CSV de totales** (con `,` o con `;` para Excel en español).

El análisis lo hace la librería [recordlayout](https://github.com/facundogirardi/recordlayout), que también
tiene su propia CLI. Esta aplicación le agrega la interfaz web.

## Arquitectura

```
web/ (TypeScript + Vite)  ──npm run build──▶  internal/web/dist  ──go:embed──▶  binario único
                                                                                   │
navegador ──▶ POST /api/analyze (multipart) ──▶ internal/server ──▶ recordlayout/analyze + export
```

- **Backend:** Go con `net/http` (los patrones de ruteo de Go 1.22) y logs JSON con `slog`. Tiene límites
  de tamaño, headers de seguridad (CSP estricta) y apagado ordenado con SIGTERM, como pide Cloud Run.
- **Frontend:** TypeScript estricto sin framework. Arma el DOM sin `innerHTML`, así que el contenido de un
  fuente nunca se interpreta como HTML. Detecta el lenguaje en vivo mientras escribís y admite drag & drop
  (si soltás varios archivos, el primero es el programa y el resto va a la biblioteca). Tiene filtro de
  campos y modo oscuro.
- **Despliegue:** un único contenedor distroless que corre como usuario no root.

## API

| Método | Ruta | Descripción |
|---|---|---|
| `POST` | `/api/analyze` | multipart: `programa` (archivo) o `fuente` + `nombre`, `biblioteca` (0..n archivos), `lenguaje` (`cobol`, `natural` o vacío), `expandir=1`, `formato` (`json`, `documento`, `csv`, `totales-csv`), `separador` (`,` o `;`) |
| `POST` | `/api/detect` | body con el fuente en texto plano → `{lenguaje, confianza, puntaje_cobol, puntaje_natural}` |
| `GET` | `/api/samples` | programas de ejemplo embebidos |
| `GET` | `/healthz` | health check |

```bash
curl -F programa=@MOVIM.cbl -F biblioteca=@CLIENTE.cpy http://localhost:8080/api/analyze
curl -F programa=@MOVIM.cbl -F biblioteca=@CLIENTE.cpy -F formato=csv -F separador=';' \
     -o MOVIM.csv http://localhost:8080/api/analyze
```

La respuesta JSON es `{deteccion, documento, biblioteca}`. `documento` tiene el mismo formato que el JSON de
la CLI de recordlayout: registros con sus `campos` y `totales`, más `importados` y `advertencias`.

## Desarrollo

Requisitos: Go 1.22 o superior y Node 22.

```bash
# backend (si no se compiló el frontend, sirve solo la API)
go run ./cmd/server

# frontend con recarga en caliente; las llamadas a /api van al backend en :8080
cd web && npm install && npm run dev

# build completo
cd web && npm run build && cd .. && go build -o server ./cmd/server
```

Los tests (`go test ./...`) usan los programas de ejemplo de `internal/samples/files`.

## Docker / Cloud Run

```bash
docker build -t recordlayout-web .
docker run -p 8080:8080 recordlayout-web
```

El servidor escucha en `$PORT`. No guarda estado: los archivos se procesan en memoria y se descartan al terminar
cada solicitud.

### Despliegue continuo

Cada push a `main` que pasa la CI se despliega solo ([deploy.yml](.github/workflows/deploy.yml)):

1. Construye la imagen y la sube a Artifact Registry.
2. Hace el deploy en Cloud Run.
3. Corre un smoke test contra la URL pública.

GitHub Actions se autentica con **Workload Identity Federation**, sin claves de cuenta de servicio:

- solo los repos del owner pueden obtener credenciales;
- la cuenta de despliegue tiene permisos mínimos;
- la app corre con una cuenta de servicio sin roles.

El costo queda acotado: escala a cero sin tráfico, tiene como máximo 2 instancias de 256 MiB y Artifact Registry
conserva solo las últimas imágenes. Con uso normal entra en la capa gratuita de Cloud Run.

Configuración inicial, una sola vez, desde [Cloud Shell](https://shell.cloud.google.com):

```bash
gh repo clone facundogirardi/recordlayout-web && cd recordlayout-web
./deploy/setup-gcp.sh MI-PROYECTO        # habilita APIs, crea Artifact Registry, cuentas de servicio y WIF
# el script también carga las variables del repo en GitHub; después:
gh workflow run deploy -R facundogirardi/recordlayout-web
```

Mientras el repo no tenga las variables de GCP, el workflow de deploy se saltea sin fallar.

## Licencia

MIT
