package labs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ErrLabsUnauthorized indicates HTB Labs rejected the configured bearer token (HTTP 401).
var ErrLabsUnauthorized = errors.New("HTTP 401: HTB Labs token expirado o invalido")

// ErrOfficialWriteupVIPRequired indicates the official HTB walkthrough PDF requires VIP access.
var ErrOfficialWriteupVIPRequired = errors.New("writeup oficial requiere VIP en HTB")

// HasOfficialHTBWriteup reports whether HTB provides an official writeup for the machine.
// Starting Point and Retired machines have official writeups; active non-SP machines do not.
func HasOfficialHTBWriteup(mc Machine) bool {
	return strings.TrimSpace(mc.Name) != "" && (mc.IsStartingPoint || mc.Retired)
}

// OfficialHTBWriteupPageURL returns the canonical HTB web page for a machine's official writeup.
func OfficialHTBWriteupPageURL(mc Machine) string {
	if !HasOfficialHTBWriteup(mc) {
		return ""
	}
	return "https://app.hackthebox.com/machines/" + strings.ReplaceAll(strings.TrimSpace(mc.Name), " ", "%20")
}

// FetchOfficialWriteupPDFURL resolves the live presigned S3 PDF URL for an official HTB writeup.
func FetchOfficialWriteupPDFURL(client *http.Client, machineID int) (string, error) {
	return FetchOfficialWriteupPDFURLWithBase(client, APIBase, machineID)
}

// FetchOfficialWriteupPDFURLWithBase resolves the official HTB writeup PDF URL against a custom API base URL.
// Presigned S3 URLs returned by HTB are short-lived and must not be persisted or logged.
func FetchOfficialWriteupPDFURLWithBase(client *http.Client, baseURL string, machineID int) (string, error) {
	if client == nil {
		return "", errors.New("cliente HTTP de HTB Labs no inicializado")
	}
	if machineID <= 0 {
		return "", errors.New("ID de maquina invalido para consultar writeup oficial")
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	endpoint := fmt.Sprintf("%s/machine/writeup/%d", base, machineID)

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("no se pudo consultar writeup oficial HTB: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return "", ErrLabsUnauthorized
	case http.StatusForbidden, http.StatusBadRequest:
		return "", ErrOfficialWriteupVIPRequired
	case http.StatusOK:
		var payload struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
			return "", fmt.Errorf("respuesta JSON invalida de HTB writeup: %w", err)
		}
		u := strings.TrimSpace(payload.URL)
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			return "", errors.New("HTB no devolvio una URL PDF valida para el writeup oficial")
		}
		return u, nil
	default:
		return "", fmt.Errorf("HTB Labs devolvio HTTP %d al consultar writeup oficial", resp.StatusCode)
	}
}
