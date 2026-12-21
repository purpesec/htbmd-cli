# HTB2MD

**Hack The Box Academy y Labs desde la terminal.** Exporta módulos a Markdown, HTML autocontenido y PDF desde una TUI interactiva o mediante la CLI. Un único binario para Linux, Windows y macOS, sin dependencias de Go.

![Interfaz de HTB2MD](docs/tui.png)

## Instalación

```bash
npm install -g htb2md
```

También puedes instalarlo con Go:

```bash
go install github.com/purpesec/htbmd-cli/cmd/htbmd@latest
```

## Uso

```bash
htbmd              # abrir la TUI
htb2md -login      # iniciar sesión con el navegador
htbmd -m 19        # exportar un módulo por ID, nombre o URL
htbmd -download_area Offensive
htbmd -download_path CPTS
htbmd -progress all
```

En Windows, macOS o Linux con escritorio, 
`[1]` inicia sesión con HTB mediante SSO. En un servidor SSH sin entorno gráfico, pulsa `[1]` para ver el enlace 
o abre `[4] Configuración` para introducir tu cookie manualmente.

## Funcionalidades

- **TUI interactiva** con navegación por teclado y ratón, búsqueda, filtros por área, selección múltiple y descarga por lotes.
- **Academy:** catálogo completo, paths, progreso, desbloqueo opcional de módulos gratuitos y comprobación de sesión.
- **Exportación:** Markdown con imágenes locales, Markdown autocontenido con imágenes Base64 y PDF.
- **Labs:** máquinas, máquinas retiradas, Starting Point, writeups oficiales, VPN, despliegue y automatización con Nmap/SearchSploit.
- **Organización:** carpetas por área, compatibilidad con Obsidian, control de duplicados y reanudación de descargas.
- **CLI y TUI** comparten configuración, sesión, descargas cancelables y salida JSON/TSV para scripts.

Para el PDF usa **WeasyPrint**, **Chromium**, **Chrome**, **Edge**, **Brave**, **wkhtmltopdf** o **Pandoc**. La configuración se guarda en `~/.config/htbacademy2md/.env`.

## Binarios

Descarga el ejecutable de tu sistema desde la [versión v1.5.0](https://github.com/purpesec/htbmd-cli/releases/tag/v1.5.0):

| Sistema | Arquitectura | Descarga |
|---|---|---|
| Linux | x86-64 | [htbmd_1.5.0_linux_amd64.tar.gz](https://github.com/purpesec/htbmd-cli/releases/download/v1.5.0/htbmd_1.5.0_linux_amd64.tar.gz) |
| Linux | ARM64 | [htbmd_1.5.0_linux_arm64.tar.gz](https://github.com/purpesec/htbmd-cli/releases/download/v1.5.0/htbmd_1.5.0_linux_arm64.tar.gz) |
| Windows | x86-64 | [htbmd_1.5.0_windows_amd64.zip](https://github.com/purpesec/htbmd-cli/releases/download/v1.5.0/htbmd_1.5.0_windows_amd64.zip) |
| Windows | ARM64 | [htbmd_1.5.0_windows_arm64.zip](https://github.com/purpesec/htbmd-cli/releases/download/v1.5.0/htbmd_1.5.0_windows_arm64.zip) |
| macOS | Intel | [htbmd_1.5.0_darwin_amd64.tar.gz](https://github.com/purpesec/htbmd-cli/releases/download/v1.5.0/htbmd_1.5.0_darwin_amd64.tar.gz) |
| macOS | Apple Silicon | [htbmd_1.5.0_darwin_arm64.tar.gz](https://github.com/purpesec/htbmd-cli/releases/download/v1.5.0/htbmd_1.5.0_darwin_arm64.tar.gz) |

También están disponibles en [GitHub Releases](https://github.com/purpesec/htbmd-cli/releases) y [npm](https://www.npmjs.com/package/htb2md).

## Licencia

MIT
