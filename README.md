# recordlayout-web

[![ci](https://github.com/facundogirardi/recordlayout-web/actions/workflows/ci.yml/badge.svg)](https://github.com/facundogirardi/recordlayout-web/actions/workflows/ci.yml)

**Demo:** <https://recordlayout-web-copognmqpa-uc.a.run.app> · [con un ejemplo cargado](https://recordlayout-web-copognmqpa-uc.a.run.app/#ejemplo=MOVIM.cbl)

Aplicación web para documentar **diseños de registro** de programas mainframe. Subís un programa **COBOL** o
**Natural (Software AG)**. La aplicación:

1. **detecta el lenguaje** y muestra la confianza;
2. encuentra los diseños **propios** (FD, WORKING-STORAGE, LINKAGE, DEFINE DATA) y los **importados**
   (`COPY … REPLACING`, `LOCAL/PARAMETER/GLOBAL USING`);
3. te avisa qué copybooks o data areas faltan, para que los subas;
4. muestra cada campo con nivel, tipo, formato, **desde/hasta**, longitud y totales por registro;
5. exporta a **JSON**, **CSV de campos** y **CSV de totales** (con `,` o con `;` para Excel en español). Si el
   programa tiene muchos diseños, podés elegir uno o varios y la descarga incluye solo esos, con los totales
   recalculados.

El análisis lo hace la librería [recordlayout](https://github.com/facundogirardi/recordlayout), que también
tiene su propia CLI. Esta aplicación le agrega la interfaz web.

## Objetivo

- Que cualquier persona del equipo pueda documentar los **diseños de registro** de un programa COBOL o Natural desde el navegador, sin instalar nada.
- Detecta qué copybooks o data areas faltan y exporta el resultado a Excel, CSV o JSON.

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
  campos, selección de diseños a exportar y tema oscuro/claro compartido con
  [go-scraper](https://github.com/facundogirardi/go-scraper).
- **Despliegue:** un único contenedor distroless que corre como usuario no root.

## API

| Método | Ruta | Descripción |
|---|---|---|
| `POST` | `/api/analyze` | multipart: `programa` (archivo) o `fuente` + `nombre`, `biblioteca` (0..n archivos), `lenguaje` (`cobol`, `natural` o vacío), `expandir=1`, `formato` (`json`, `documento`, `csv`, `totales-csv`), `separador` (`,` o `;`), `registro` (0..n índices de los diseños a exportar; vacío = todos) |
| `POST` | `/api/detect` | body con el fuente en texto plano → `{lenguaje, confianza, puntaje_cobol, puntaje_natural}` |
| `GET` | `/api/samples` | programas de ejemplo embebidos |
| `GET` | `/health` | health check (también `/healthz`, salvo en Cloud Run, que reserva esa ruta) |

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

Mientras el repo no tenga las variables de GCP, el workflow de deploy se saltea (queda como *skipped*) sin fallar.

### Configuración inicial en GCP (una sola vez)

No hace falta instalar nada en tu máquina: todo se hace desde la consola web de GCP.

1. **Crear el proyecto.** En <https://console.cloud.google.com>, abrí el selector de proyecto (arriba a la
   izquierda) → **New project**. Anotá el **Project ID**, que puede ser distinto del nombre: GCP a veces le agrega
   números.
2. **Vincular la facturación.** Andá a ☰ → **Billing** → **My projects** y asociá una cuenta de facturación al
   proyecto. Cloud Run tiene capa gratuita, pero igual la pide.
3. **Crear una alerta de presupuesto (recomendado).** En ☰ → **Billing** → **Budgets & alerts**, creá una alerta
   de USD 5 para recibir un mail si el gasto sube.
4. **Abrir Cloud Shell.** Es el ícono `>_` arriba a la derecha de la consola: una terminal en el navegador que ya
   trae `gcloud` y `gh`.
5. **Correr el script de configuración**, cambiando `MI-PROJECT-ID` por el ID del paso 1:

   ```bash
   gh auth login        # GitHub.com → Login with a web browser
   gh repo clone facundogirardi/recordlayout-web && cd recordlayout-web
   gcloud config set project MI-PROJECT-ID
   ./deploy/setup-gcp.sh MI-PROJECT-ID
   ```

   El script hace lo siguiente:

   - habilita las APIs;
   - crea el repositorio de imágenes con limpieza automática;
   - crea las cuentas de servicio y el acceso sin claves desde GitHub;
   - carga las variables `GCP_*` en el repo.

   Tiene que terminar con `facundogirardi/recordlayout-web listo`. Se puede volver a ejecutar sin problema: no
   duplica nada.
6. **Desplegar.** Corré `gh workflow run deploy -R facundogirardi/recordlayout-web`, o en GitHub andá a
   **Actions** → **deploy** → **Run workflow**. Después de esto, cada push a `main` se despliega solo.

### Dónde ver la web

- **En la consola de GCP:** ☰ → **Cloud Run** → servicio `recordlayout-web`. La URL (`https://recordlayout-web-….run.app`)
  aparece arriba. Desde ahí también se ven las métricas, los logs y las revisiones.
- **En GitHub:** **Actions** → la ejecución de **deploy**. La URL figura en el resumen y en el entorno `cloud-run`.
- **Desde Cloud Shell:**
  `gcloud run services describe recordlayout-web --region us-central1 --format 'value(status.url)'`

### Problemas frecuentes

| Síntoma | Causa | Solución |
|---|---|---|
| El deploy queda *skipped* | El repo no tiene las variables `GCP_*` | Correr el paso 5 hasta el final. Las variables se ven en GitHub → Settings → Secrets and variables → Actions → Variables. |
| `Projects instance [...] not found` | El ID del proyecto es otro | Ver el ID real con `gcloud projects list` (columna PROJECT_ID). |
| Error de *billing* al habilitar las APIs | El proyecto no tiene facturación | Ir a Billing → My projects → Change billing. Después, volver a correr el script. |
| `gh no tiene sesión iniciada` | Falta `gh auth login` en Cloud Shell | Iniciar sesión y volver a correr el script, o cargar a mano las variables que imprime. |
| El script se corta a mitad de camino | Un paso falló o se cerró la sesión | Volver a correrlo: retoma sin duplicar nada. |
| En el deploy: `Permission denied` o `unauthorized_client` | El script no llegó a configurar WIF o los permisos | Volver a correr el script hasta que termine con `listo`. |

### Costo

Con el tráfico de un portfolio, el costo es prácticamente cero: Cloud Run cobra solo mientras atiende requests y
escala a cero. Para dar de baja todo, borrá el servicio en Cloud Run o directamente el proyecto
(☰ → IAM & Admin → Settings → **Shut down**).

## Flujo de trabajo con Git

- `main` es la rama estable: siempre compila y pasa los tests.
- Cada cambio se hace en una rama corta que sale de `main`, con un prefijo según el tipo: `feat/`, `fix/`, `docs/` o `chore/`.
- Los commits son chicos y describen qué cambia y por qué (por ejemplo, `fix: redondeo de importes negativos`).
- Se abre un Pull Request contra `main`. GitHub Actions corre `gofmt`, `go vet`, los tests con `-race`, el typecheck y build del frontend, y la verificación de que el frontend quedó embebido. Se mergea solo con el CI en verde.

```bash
git switch main && git pull
git switch -c feat/mi-cambio
# cambios + tests; antes de subir, lo mismo que corre el CI:
gofmt -l . && go vet ./... && go test -race ./...
cd web && npm ci && npm run typecheck && npm run build
git add -A && git commit -m "feat: descripción del cambio"
git push -u origin feat/mi-cambio
gh pr create --fill
```

Cuando el CI de `main` termina en verde, el workflow `deploy` construye la imagen y la publica en **Cloud Run** (servicio `recordlayout-web`) sin pasos manuales. También se puede lanzar a mano desde *Actions → deploy → Run workflow*. Para volver atrás, se revierte el commit (`git revert`) y el pipeline despliega la versión anterior.

## Licencia

MIT

<!-- portfolio:start -->
---

### Más proyectos

Este repo forma parte de mi portfolio de **Go, Cloud (GCP), Python e IA aplicada a la modernización mainframe**.

| Proyecto | Qué hace | Stack |
|---|---|---|
| [legacy2go-ai](https://github.com/facundogirardi/legacy2go-ai) | Traduce Natural, COBOL y JCL a Go idiomático usando Claude | Go · IA |
| [mainframe-mcp](https://github.com/facundogirardi/mainframe-mcp) | Servidor MCP para que agentes de IA analicen JCL de z/OS | Python · MCP |
| [recordlayout](https://github.com/facundogirardi/recordlayout) | CLI de diseños de registro a JSON/CSV con totales | Go |
| [gcp-mainframe-ingest](https://github.com/facundogirardi/gcp-mainframe-ingest) | Pipeline serverless GCS → Eventarc → Cloud Run → BigQuery con Terraform | Go · GCP |
| [go-scraper](https://github.com/facundogirardi/go-scraper) | Crawler concurrente con CLI y versión web en tiempo real ([demo](https://go-scraper-web-copognmqpa-uc.a.run.app)) | Go · TypeScript · Cloud Run |
| [mfconv](https://github.com/facundogirardi/mfconv) | Conversor de archivos mainframe (EBCDIC, COMP-3) a CSV/JSONL | Rust |
| [go-para-natural](https://github.com/facundogirardi/go-para-natural) | Curso de Go para programadores Natural/ADABAS | Go |

[Perfil de GitHub](https://github.com/facundogirardi) · [CV](https://storage.googleapis.com/cv-facundo-2026/CV-Facundo-Girardi.pdf) · [LinkedIn](https://www.linkedin.com/in/facundo-girardi/)
<!-- portfolio:end -->
