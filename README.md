# htbacademy2md-cli

A Go CLI tool and interactive PowerShell selector to export **HTB Academy** modules to Markdown for offline study.

## Features

- Exports an entire module (all sections) into a single `.md` file.
- Lists and searches the public Academy catalogue without signing in; exports by exact name or public preview URL.
- **Multi-language support**: downloads HTB Academy's AI-translated content (`-lang es`, `fr`, `ja`, ...).
- Option to download images locally (`-local_images`) or keep them referenced by URL.
- Authenticates via session cookie (`htb_academy_session`) — no password or 2FA required.
- Optional local or global `.env` configuration file.

---

## Requirements

- **Go 1.25 or higher** (check your version with `go version`).
- An [HTB Academy](https://academy.hackthebox.com) account with access to the module you want to export.

---

## Installation

### 1. Clone the repository and build

```bash
gh repo clone purpesec/htbacademy2md-cli
cd htbacademy2md-cli
go build -o htbacademy2md ./src
```

> **Windows (PowerShell / CMD):**
> ```powershell
> go build -o htbacademy2md.exe ./src
> ```

### 2. (Optional) Add to your `PATH` to run from anywhere

If you want to run `htbacademy2md` from any directory without typing `./htbacademy2md`:

```bash
# Option A: system-wide (Linux / macOS)
sudo mv htbacademy2md /usr/local/bin/

# Option B: current user only (make sure ~/.local/bin is in your PATH)
mkdir -p ~/.local/bin
mv htbacademy2md ~/.local/bin/
```

If you prefer **not to move it**, simply run it as `./htbacademy2md` from the repository root (or `.\htbacademy2md.exe` on Windows).

### 3. Verify the installation

```bash
htbacademy2md -h
# or if you didn't move it to your PATH:
./htbacademy2md -h
```

### Interactive terminal selector (PowerShell)

Open the selector from the repository folder. No GUI or prebuilt executable is
required; the script uses `go run`:

```powershell
.\selector.ps1
```

Press `B`, enter a search term such as `Nmap`, and enter the number shown next
to the module to export it. Use `A` to filter by area and `I` to choose the
language. You can also choose a destination and whether to save images locally.
Each export writes to a new subdirectory, by default under `Documents/HTB-Academy`.

Module listings show the standard unlock cost when it can be derived from the
module rewards in the [public paths catalogue](https://academy.hackthebox.com/catalogue/paths)
and [HTB's cost table](https://academy.hackthebox.com/faq). Unknown costs are
shown as **Costo no disponible**, not as free. A listed cost does not indicate
whether you already have access through your account or subscription.

Browsing does not require credentials. To export, use an `.env` in the
repository or `~/.config/htbacademy2md/`, or enter a path to your `.env` when
prompted. The regular CLI flags still work without the selector.

---

## Getting your session cookie

1. Log in to [HTB Academy](https://academy.hackthebox.com) in your browser.
2. Open **DevTools** (`F12`).
3. Go to **Application** (Chrome/Edge) or **Storage** (Firefox) → **Cookies** → `https://academy.hackthebox.com`.
4. Find the cookie named `htb_academy_session` and copy its **Value**.

The tool expects cookies in `name=value` format (using `=`, **not** `:`). For example:

```text
htb_academy_session=eyJpdiI6Ik...
```

You can also pass multiple cookies separated by `; ` (for example, `htb_academy_session=...; XSRF-TOKEN=...`).

---

## Configuration with `.env` (recommended)

To avoid passing your cookies and default options on every run, store them in a `.env` file.

### `.env` file format

- Each variable must be on its own line using **`KEY=VALUE`** syntax (always `=`, **never** `:`).
- Blank lines and lines starting with `#` are ignored.
- Wrap `HTB_COOKIES` in double quotes `"..."` (surrounding quotes are automatically stripped and prevent issues with `;` or spaces).
- Any `=` characters inside the cookie value are preserved (each line is split only on the first `=`).

**Example of a valid `.env` file:**

```env
# HTB Academy session cookies (required unless passed with -c)
HTB_COOKIES="htb_academy_session=eyJpdiI6YOUR_VALUE_HERE; XSRF-TOKEN=eyJpdiI6ANOTHER_VALUE"

# Default language (optional). Leave empty or commented out for original English.
HTB_LANG=es

# Download images locally by default (optional): true or false
HTB_LOCAL_IMAGES=true
```

> **Common formatting mistakes:**
> - ✅ Correct: `HTB_LANG=es`
> - ❌ Incorrect: `HTB_LANG: es` (using `:` causes the line to be ignored with a warning)
> - ✅ Correct: `HTB_COOKIES="htb_academy_session=abc123"`
> - ❌ Incorrect: `HTB_COOKIES="abc123"` (missing the `htb_academy_session=` prefix)

### How to create your `.env`

You have three options:

**Option A — In the current directory (`./.env`):**

```bash
cp .env.example .env
nano .env   # replace the example values with your own
```

**Option B — Global for your user (recommended if you installed the binary in your `PATH`):**

```bash
mkdir -p ~/.config/htbacademy2md
cp .env.example ~/.config/htbacademy2md/.env
nano ~/.config/htbacademy2md/.env
```

**Option C — At any custom path** using the `-env` flag:

```bash
htbacademy2md -env /path/to/my.env -m https://academy.hackthebox.com/module/112/section/1060
```

### Available variables

| Variable | Accepted values | Description | Equivalent flag |
|---|---|---|---|
| `HTB_COOKIES` | `"htb_academy_session=..."` | HTB Academy authentication cookies | `-c` |
| `HTB_LANG` | `es`, `fr`, `ja`, `hi`, `ar`, `zh`, `el` (or empty) | Default content language | `-lang` |
| `HTB_LOCAL_IMAGES` | `true` / `false` (also `1`, `yes`, `on`) | Save images locally | `-local_images` |

### Precedence order

1. **CLI flags** (always override any value from `.env`).
2. File specified with `-env PATH`.
3. `./.env` (in the directory where you run the command).
4. `~/.config/htbacademy2md/.env`.

> **Security:** `.env` is listed in `.gitignore`, so your cookies will never be committed to the repository. Never share your `.env` file.

---

## Usage

### Find a module without opening it in your browser

```bash
htbacademy2md -list
htbacademy2md -find "networking"
```

The output is a tab-separated list of names and public preview URLs from the
[official catalogue](https://academy.hackthebox.com/catalogue). Each preview URL
can be passed directly to `-m`. If you know the name, you can skip the lookup:

```bash
htbacademy2md -m "Introduction to Networking" -lang es
htbacademy2md -m https://academy.hackthebox.com/course/preview/introduction-to-networking -lang es
```

Listing and searching need internet access but no cookies. Exporting still
requires an authenticated Academy account with access to that module.

### Available flags

| Flag | Required | Description |
|---|---|---|
| `-m MODULE` | For export only | Exact module name, public preview URL, or Academy module URL (with or without a section ID). |
| `-list` | No | List all modules shown in the public catalogue and their preview URLs. |
| `-find QUERY` | No | Search the public catalogue by name or slug, case-insensitively. |
| `-json` | No | Print search or list results as JSON, including the module area. |
| `-costs` | No | Look up public unlock costs with `-list` or `-find`. Adds a third TSV column (`-` if unknown), or populates `costCubes` with `-json`. |
| `-c COOKIES` | For export if `HTB_COOKIES` is not set in `.env` | Session cookie(s) in `"htb_academy_session=VALUE"` format. |
| `-lang CODE` | No | Language code for translated content. Omit for original English. |
| `-local_images` | No | Downloads images locally into `./images/`. To disable when `HTB_LOCAL_IMAGES=true` in `.env`, pass `-local_images=false`. |
| `-env PATH` | No | Path to a custom `.env` file. |
| `-output DIR` | No | Existing output directory for the Markdown and images. |
| `-h` | No | Show help message. |

### Command examples

```bash
# 1. With .env already configured (only the module URL is needed)
htbacademy2md -m https://academy.hackthebox.com/module/112/section/1060

# 2. Without .env: passing the cookie directly (original English, remote image URLs)
htbacademy2md \
  -m https://academy.hackthebox.com/module/112/section/1060 \
  -c "htb_academy_session=YOUR_VALUE_HERE"

# 3. Without .env: export in Spanish with locally downloaded images
htbacademy2md \
  -m https://academy.hackthebox.com/module/112/section/1060 \
  -lang es \
  -local_images \
  -c "htb_academy_session=YOUR_VALUE_HERE"

# 4. With .env configured, overriding options for a single run
#    (e.g., download in original English without local images)
htbacademy2md \
  -m https://academy.hackthebox.com/module/112/section/1060 \
  -lang "" \
  -local_images=false

# 5. Using a .env file at a custom path
htbacademy2md \
  -env ~/notes/htb.env \
  -m https://academy.hackthebox.com/module/112/section/1060
```

*(If you did not move the binary to your `PATH`, replace `htbacademy2md` with `./htbacademy2md`.)*

### Supported languages (`-lang`)

HTB Academy provides AI translation for:

`es` (Spanish), `fr` (French), `ja` (Japanese), `hi` (Hindi), `ar` (Arabic), `zh` (Chinese), `el` (Greek).

If neither `-lang` nor `HTB_LANG` is set, the original English content is downloaded.

---

## Output files

When finished, the tool creates the following in your current working directory:

- `<Module Name>.md`: the full module exported as Markdown.
- `images/module-<ID>-001.png` (and subsequent images): only created when using `-local_images` or `HTB_LOCAL_IMAGES=true`.

---

## Troubleshooting

- **`HTTP 401: HTB Academy rejected the session`**
  The public catalogue can still load when your export session is invalid. Sign in again and update the `htb_academy_session` value in `HTB_COOKIES`. Press `E` in the selector to check which `.env` is selected. Never share the cookie.
- **`HTTP 403: HTB Academy denied access`**
  Confirm that the same account can open the module in your browser.
- **`Warning: ignoring malformed line X in .env`**
  That line in your `.env` file does not contain an `=` sign. Make sure you use `KEY=VALUE` and not `KEY: VALUE`.
- **`Export requires -m and HTB Academy cookies`**
  Either `-m` is missing or no cookies were found in `-c` or any `.env` file. If you ran the command from another folder, check that your `.env` exists in that folder, in `~/.config/htbacademy2md/.env`, or pass it explicitly with `-env`. For `-list` and `-find`, no `.env` file is needed.

---

## Notes

- Intended for personal use: only download modules you have access to, and do not redistribute content without HackTheBox's permission.
- Module and section titles returned by the HTB API remain in English; the section body content is downloaded in the selected language.

## Credits

Extends [htbacademy2md](https://github.com/purpesec/htbacademy2md), which is based on [htb-academy-to-md](https://github.com/Tut-k0/htb-academy-to-md).

## License

[MIT](LICENSE)
