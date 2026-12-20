# htbmd

Herramienta **CLI / TUI multiplataforma** escrita en Go para **Hack The Box Academy y HTB Labs**. Compilada en un único binario nativo (sin scripts `.sh` ni dependencias externas como `fzf`), lista para **Linux, Windows y macOS**, e instalable globalmente vía `npm`.

---

## Características principales

- **TUI interactiva nativa** (Bubble Tea + Lipgloss, tema HTB `#9fef00`):
  - Navegación por teclado y ratón (scroll, clic, doble clic) en Windows Terminal, PowerShell, Linux y macOS.
  - Pestañas por área en tiempo real: `F1:ALL` `F2:OFF` `F3:DEF` `F4:GEN` `F5:PUR` `F6:LD` (**LetsDefend**).
  - Búsqueda en vivo por nombre, slug o ID, con estado local y porcentaje de progreso.
  - Panel lateral con acceso, progreso, archivos disponibles y carpeta local.
  - Selección múltiple (`Tab`, `Ctrl-A`) y descarga masiva por área (`Enter` sobre cabecera de área).
- **Selector y descarga de Paths (`Ctrl-B`)**: filtra certificaciones (`CJCA`, `CDSA`, `CPTS`, `CWEE`...) y descarga el Path completo en paralelo.
- **SearchSploit por puerto (`[s]`)**: en la tarjeta de automatización de una máquina, tras enumerar, busca exploits en Exploit-DB para cada servicio observado (redis, ssh, httpd...), fusiona las coincidencias por versión y producto, y marca con `P` las que declaran el mismo puerto.
- **Dashboard de progreso en terminal (`Ctrl-T`)**:
  - **HTB Academy**: plan, Cubes, nivel, XP, vouchers, progreso por categoría, paths activos y módulos en curso.
  - **HTB Labs (API v4)**: rango, ownership de máquinas/challenges, distribución por SO, Pro Labs y actividad reciente (con `HTB_LABS_TOKEN` opcional).
- **Login unificado en navegador (`[1]` / `htb2md -login`) y editor de configuración (`Ctrl-E` / `htb2md -config`)**:
  - **Modo automático (SSO)**: abre tu navegador (**Brave, Edge, Chrome o Chromium**) en el login unificado de HTB (`account.hackthebox.com`), captura automáticamente tu sesión de **HTB Academy** y sincroniza en el mismo flujo el token de **HTB Labs**.
  - **Modo manual**: pega tu cookie cruda, `name=val`, JSON de Cookie-Editor o ruta `.env`, además de editar idioma, formatos, ruta de salida y workers `1-8`.
- **Exportación en 3 formatos por defecto**:
  1. `<Titulo>.md` + carpeta `images/` local.
  2. `<Titulo>-embedded.md` (autocontenido con imágenes Base64).
  3. `<Titulo>.pdf` (autodetección de `weasyprint`, `chromium`, `brave`, `google-chrome`, `wkhtmltopdf`, `pandoc` en Linux y `msedge.exe` / `chrome.exe` / `brave.exe` en Windows).
- **Desbloqueo opcional**: desactivado por defecto. `-auto_unlock` solo permite solicitar el desbloqueo cuando Academy devuelve un precio entero explícito de `0 Cubes`. El precio final depende del servicio.

---

## Instalación

### Opción 1: npm (recomendada — Windows, Linux y macOS)

```bash
npm install -g htb2md
```

Instala los comandos `htb2md` y `htbmd` de forma global. npm descarga automáticamente solo el binario nativo de tu sistema operativo y arquitectura (`@purpesec/htbmd-win32-x64`, `@purpesec/htbmd-linux-x64`, `@purpesec/htbmd-linux-arm64`, `@purpesec/htbmd-darwin-arm64`, etc.) sin necesidad de tener Go instalado.

### Opción 2: Go

```bash
go install github.com/purpesec/htbmd-cli/cmd/htbmd@latest
```

### Opción 3: Compilar desde el repositorio

```bash
git clone https://github.com/purpesec/htbmd-cli.git
cd htbmd-cli
go build -o htbmd ./cmd/htbmd
```

---

## Uso rápido

### Modo interactivo (TUI)

```bash
htbmd
```

En la primera ejecución el menú destaca `[1]` para iniciar sesión. Para introducir la cookie manualmente, abre `[4] Configuración` y elige `[2]`. El token de Labs se edita con `[9]`.

**SSH sin escritorio gráfico:** pulsa `[1] Iniciar sesión`. Si el navegador no puede abrirse, verás la URL de [Academy](https://academy.hackthebox.com/login) debajo del menú de Inicio. Ábrela en tu PC. La sesión del navegador no se comparte automáticamente por SSH: para completar el acceso manual, abre `[4] Configuración` en el servidor y elige `[2]` para Academy o `[9]` para el token de [HTB Labs](https://app.hackthebox.com/profile/settings). Desde la CLI, `-login` muestra los enlaces y `-config` abre la configuración.

La interfaz se adapta desde **40 columnas × 12 filas**. En terminales amplias, Inicio muestra el inventario local y el catálogo añade un panel de detalle. `›` indica la fila actual, `+` una selección y los corchetes la pestaña activa, incluso con `NO_COLOR=1`. Inicio muestra `Academy con sesión` tras cargar el catálogo autenticado. Una cookie guardada o un catálogo en caché no bastan para mostrar ese estado. Para actualizarlo, entra en Academy y pulsa `Ctrl-R`.

En Academy puedes usar los números o hacer clic en las pestañas. En el catálogo, un clic selecciona una fila y un doble clic equivale a `Enter`. **Sobre el encabezado de un área, `Enter` exporta el área completa**, aunque haya filtros. Si has marcado módulos, la selección tiene prioridad.

| Atajo | Acción |
|---|---|
| `?` | Mostrar u ocultar los atajos del catálogo sin perder la selección |
| `/` | Buscar por nombre, slug o ID; `Enter` fija la búsqueda y `Esc` la limpia |
| `F1` – `F6` | Filtrar por área (`ALL`, `OFF`, `DEF`, `GEN`, `PUR`, `LD`) |
| `Tab` o `Espacio` | Marcar o desmarcar el módulo actual |
| `Ctrl-A` / `Ctrl-D` | Marcar todos los resultados filtrados / limpiar la selección |
| `Enter` | Exportar selección, módulo actual o área completa |
| `Ctrl-B` | Abrir selector de **Paths** (CJCA, CDSA, CPTS...) |
| `Ctrl-T` | Ver dashboard de progreso **Academy / Labs** |
| `Ctrl-E` | Abrir editor de configuración (`.env`) |
| `Ctrl-G` | Alternar vista agrupada por área / lista plana |
| `Ctrl-F` | Alternar filtros de estado: disponibles, pendientes, en curso, favoritos y locales |
| `Ctrl-R` | Recargar catálogo desde HTB Academy |
| `Esc` / `Ctrl-C` | Volver / salir. Durante una descarga, `Esc` cancela el lote y `Ctrl-C` cancela y sale. |

### Modo CLI directo

```bash
# Iniciar sesión en navegador (captura automática de Academy + HTB Labs vía SSO)
htb2md -login

# Abrir editor de configuración directamente
htb2md -config

# Exportar un módulo por ID, nombre o URL
htbmd -m 19
htbmd -m "Network Enumeration with Nmap"

# Permitir desbloqueo de módulos con coste confirmado de cero solo en esta ejecución
htbmd -m 19 -auto_unlock

# Descargar un área completa o todas
htbmd -download_area Offensive -workers 4
htbmd -download_area LetsDefend
htbmd -download_area all

# Listar y descargar Paths
htbmd -list_paths
htbmd -download_path CJCA

# Ver progreso en terminal (o en JSON)
htbmd -progress academy
htbmd -progress labs
htbmd -progress all
htbmd -progress academy -json

# Listar o buscar módulos
htbmd -list -group -only_available
htbmd -find "Active Directory" -tsv

# Exportación por lotes
htbmd -batch "19,35,75" -workers 3
htbmd -batch_file modules.txt
```

---

## Configuración (`.env`)

La configuración privada se guarda en `~/.config/htbacademy2md/.env`. Puedes crearla con `htbmd -config`. Si `./.env` contiene ajustes de HTB, se aplican como preferencias locales de solo lectura. Para editar ese archivo expresamente usa `htbmd -env .env -config` (o `htbmd -env .env -login`). Esta opción solo lee el archivo indicado y preserva las claves ajenas a HTB. Importar una cookie desde otro archivo no cambia el destino de escritura.

```env
HTB_COOKIES="htb_academy_session=TU_VALOR; XSRF-TOKEN=TU_VALOR"
HTB_LABS_TOKEN=""
HTB_LANG=es
HTB_LOCAL_IMAGES=true
HTB_EMBED_IMAGES=true
HTB_PDF=true
HTB_OUTPUT_DIR="~/HTB-Academy"
HTB_WORKERS=3
```

> **Tip**: para generar PDF y usar el login automático en Windows basta con tener **Microsoft Edge, Google Chrome o Brave** instalado. En Linux/Kali puedes instalar `weasyprint` (`sudo apt install weasyprint`) o Chromium/Brave.

### Integridad de las exportaciones

- La primera descarga conserva el nombre habitual. Otros idiomas del mismo módulo usan el sufijo `-<id>-<idioma>` y sus propias imágenes.
- La CLI y la TUI omiten por defecto las exportaciones completas, incluso al elegir un solo módulo. Para volver a descargar usa `htbmd -skip_existing=false` (TUI) o `htbmd -m 19 -skip_existing=false` (CLI).
- Si cancelas o caduca la sesión, se detiene la cola y se conservan los archivos guardados. La CLI devuelve `130` al interrumpir una descarga con `Ctrl-C`.
- El catálogo y el panel de progreso comparten el inventario local. Se actualiza al terminar una descarga o cambiar la carpeta de salida. Si modificas archivos fuera de la aplicación, pulsa `Ctrl-R` en el catálogo o `r` en el panel de progreso.
- Si faltan textos o no se pueden guardar las imágenes solicitadas, la exportación informa del fallo. `-pdf=true` exige un PDF en la CLI; si el PDF solo está activado por configuración, un fallo del conversor genera un aviso.
- El índice generado para Obsidian se llama `HTB-Academy-INDEX.md`. Solo incluye documentos de Academy identificados por su cabecera y nunca sustituye un `INDEX.md` personal.

---

## Estructura del proyecto

```text
htbmd-cli/
├── cmd/htbmd/          # Punto de entrada del binario único
├── internal/
│   ├── academy/        # Cliente API v2/v3, catálogo, búsqueda, paths y exportación individual
│   ├── auth/           # Inicio de sesión en navegador
│   ├── cli/            # Argumentos, comandos y códigos de salida
│   ├── config/         # Lectura/escritura .env y normalización de cookies/JSON
│   ├── export/         # Planificación de lotes, concurrencia, cancelación y eventos
│   ├── labs/           # Cliente HTB Labs API v4 (Bearer token)
│   ├── markdown/       # Limpieza Markdown, imágenes paralelas/Base64 y PDF multiplataforma
│   ├── parallel/       # Concurrencia acotada para secciones, imágenes y páginas del catálogo
│   ├── service/        # Catálogo, sesión y progreso compartidos por CLI y TUI
│   ├── storage/        # Escritura atómica de documentos, configuración y cachés
│   └── tui/            # Pantallas Bubble Tea, navegación y presentación en terminal
├── npm/                # Paquete npm `htbmd` + script de empaquetado por plataforma
├── .goreleaser.yaml    # Compilación cruzada (Linux/Windows/macOS × amd64/arm64)
└── .github/workflows/  # CI y publicación automática en GitHub Releases + npm
```

---

## Medir el rendimiento local

Los benchmarks usan un servidor HTTP local y directorios temporales. No requieren credenciales. Para comparar dos revisiones, usa la misma máquina y versión de Go.

```bash
go test ./internal/academy -run '^$' -bench '^BenchmarkExportEmbedded$' -benchmem -benchtime=5x -count=5 -cpu=4
go test ./internal/markdown -run '^$' -bench '^BenchmarkScanLocalDownloads$' -benchmem -benchtime=50x -count=5 -cpu=4
```

El primer caso exporta Markdown local e incrustado con 24 imágenes de 128 KiB, sin conversión a PDF. El segundo recorre 100 carpetas de módulos con 900 archivos en total. Compara la mediana de `ns/op` (tiempo) y `B/op` (bytes asignados en total por operación). Esta última métrica no mide el pico de RAM.

## Publicación de releases (GitHub + npm)

El flujo `.github/workflows/release.yml` automatiza todo al crear un tag `v*`:

1. Genera un **Automation Token** en [npmjs.com](https://www.npmjs.com/) y añádelo como secreto `NPM_TOKEN` en GitHub (`Settings -> Secrets and variables -> Actions`).
2. Crea y sube un tag semántico:
   ```bash
   git tag v1.0.0
   git push origin v1.0.0
   ```
3. GitHub Actions compila los 6 binarios con GoReleaser, genera los subpaquetes `@purpesec/htbmd-<os>-<arch>` y publica `htb2md` en npmjs.com.

---

## Licencia

MIT — consulta [LICENSE](LICENSE).
