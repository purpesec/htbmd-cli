package labs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ActiveMachineInfo describes the machine currently active/spawning on the user's HTB account.
type ActiveMachineInfo struct {
	ID         int
	Name       string
	IP         string
	IsSpawning bool
}

// FetchActiveMachineWithBase inspects GET <baseURL>/machine/active.
func FetchActiveMachineWithBase(client *http.Client, baseURL string) (ActiveMachineInfo, error) {
	if client == nil {
		return ActiveMachineInfo{}, errors.New("cliente HTTP de HTB Labs no inicializado")
	}
	base := strings.TrimRight(baseURL, "/")
	var active struct {
		Info *struct {
			ID         int    `json:"id"`
			Name       string `json:"name"`
			IP         string `json:"ip"`
			IsSpawning bool   `json:"isSpawning"`
		} `json:"info"`
	}
	if err := getJSON(client, base+"/machine/active", "active machine", &active); err != nil {
		return ActiveMachineInfo{}, err
	}
	if active.Info == nil {
		return ActiveMachineInfo{}, nil
	}
	return ActiveMachineInfo{
		ID:         active.Info.ID,
		Name:       strings.TrimSpace(active.Info.Name),
		IP:         strings.TrimSpace(active.Info.IP),
		IsSpawning: active.Info.IsSpawning,
	}, nil
}

// TerminateMachineWithBase terminates an active HTB machine so a different target can be spawned.
func TerminateMachineWithBase(ctx context.Context, client *http.Client, baseURL string, machineID int) error {
	if client == nil || machineID <= 0 {
		return nil
	}
	base := strings.TrimRight(baseURL, "/")
	payload, _ := json.Marshal(map[string]int{"machine_id": machineID})

	for _, ep := range []string{"/vm/terminate", "/machine/stop"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+ep, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")

		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("no se pudo apagar máquina anterior en HTB Labs: %w", err)
		}
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		var errResp struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(bodyBytes, &errResp)
		msg := strings.TrimSpace(errResp.Message)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d al apagar máquina #%d", resp.StatusCode, machineID)
		}
		return fmt.Errorf("HTB Labs: %s", msg)
	}
	return fmt.Errorf("no se pudo apagar la máquina activa #%d en HTB Labs", machineID)
}

func machineMatchesActive(mc Machine, machineID int, act ActiveMachineInfo) bool {
	if act.ID <= 0 && act.Name == "" {
		return false
	}
	if (machineID > 0 && act.ID == machineID) || (mc.ID > 0 && act.ID == mc.ID) {
		return true
	}
	return strings.TrimSpace(mc.Name) != "" && strings.EqualFold(act.Name, strings.TrimSpace(mc.Name))
}

// FetchMachineTargetIP checks if the specific machine mc already has an active IP assigned on HTB Labs.
// Note: HTB's /machine/profile/<name> echoes whichever machine is currently active on the account in
// info.ip even when playInfo.isActive and playInfo.isSpawned are false, so we never trust info.ip
// unless this exact machine is active/spawned.
func FetchMachineTargetIP(client *http.Client, mc Machine) (ip string, machineID int, isSpawning bool, err error) {
	return FetchMachineTargetIPWithBase(client, APIBase, mc)
}

func FetchMachineTargetIPWithBase(client *http.Client, baseURL string, mc Machine) (ip string, machineID int, isSpawning bool, err error) {
	if client == nil {
		return "", mc.ID, false, errors.New("cliente HTTP de HTB Labs no inicializado")
	}
	base := strings.TrimRight(baseURL, "/")
	machineID = mc.ID

	if act, aerr := FetchActiveMachineWithBase(client, base); aerr == nil && machineMatchesActive(mc, machineID, act) {
		if act.ID > 0 {
			machineID = act.ID
		}
		if act.IP != "" {
			return act.IP, machineID, false, nil
		}
		if act.IsSpawning {
			isSpawning = true
		}
	}

	if name := strings.TrimSpace(mc.Name); name != "" {
		var prof struct {
			Info struct {
				ID       int    `json:"id"`
				Name     string `json:"name"`
				IP       string `json:"ip"`
				PlayInfo struct {
					IsSpawned  bool `json:"isSpawned"`
					IsSpawning bool `json:"isSpawning"`
					IsActive   bool `json:"isActive"`
				} `json:"playInfo"`
			} `json:"info"`
		}
		if gerr := getJSON(client, base+"/machine/profile/"+url.PathEscape(name), "machine profile "+name, &prof); gerr == nil {
			if prof.Info.ID > 0 {
				machineID = prof.Info.ID
			}
			if prof.Info.PlayInfo.IsSpawning {
				isSpawning = true
			}
			if (prof.Info.PlayInfo.IsActive || prof.Info.PlayInfo.IsSpawned) && strings.TrimSpace(prof.Info.IP) != "" {
				return strings.TrimSpace(prof.Info.IP), machineID, false, nil
			}
		}
	}

	return "", machineID, isSpawning, nil
}

// ResolveOrSpawnMachineIP obtains the machine's live target IP on HTB Labs,
// terminating any different active machine first and spawning mc if needed.
func ResolveOrSpawnMachineIP(ctx context.Context, labsToken string, mc Machine, onPhase func(string)) (string, error) {
	if strings.TrimSpace(labsToken) == "" {
		return "", errors.New("configura tu sesión HTB Labs ([1] Login SSO) para obtener/encender la IP de la máquina")
	}
	client, err := NewClient(labsToken)
	if err != nil {
		return "", err
	}
	return EnsureMachineTargetIPWithBase(ctx, client, APIBase, mc, 3*time.Second, 95*time.Second, onPhase)
}

func EnsureMachineTargetIPWithBase(ctx context.Context, client *http.Client, baseURL string, mc Machine,
	pollInterval, maxWait time.Duration, onPhase func(string)) (string, error) {
	emit := func(msg string) {
		if onPhase != nil && msg != "" {
			onPhase(msg)
		}
	}
	base := strings.TrimRight(baseURL, "/")
	if pollInterval <= 0 {
		pollInterval = 3 * time.Second
	}
	if maxWait <= 0 {
		maxWait = 60 * time.Second
	}

	emit("Consultando IP de " + mc.Name + " en HTB Labs...")
	ip, id, spawning, _ := FetchMachineTargetIPWithBase(client, base, mc)
	if ip != "" {
		return ip, nil
	}
	if id <= 0 {
		return "", fmt.Errorf("no se pudo resolver el ID de %s en HTB Labs; escribe la IP manualmente", mc.Name)
	}

	if !spawning {
		// If another HTB machine is currently running, terminate it first so /vm/spawn succeeds cleanly.
		if act, aerr := FetchActiveMachineWithBase(client, base); aerr == nil && act.ID > 0 && !machineMatchesActive(mc, id, act) {
			emit("Apagando máquina anterior (" + act.Name + ") en HTB Labs...")
			if terr := TerminateMachineWithBase(ctx, client, base, act.ID); terr != nil {
				return "", terr
			}
			termWait := min(25*time.Second, maxWait)
			termDeadline := time.Now().Add(termWait)
			for time.Now().Before(termDeadline) {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				cur, cerr := FetchActiveMachineWithBase(client, base)
				if cerr == nil && (cur.ID == 0 || cur.ID == id) {
					break
				}
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-time.After(pollInterval):
				}
			}
		}

		emit("Encendiendo instancia de " + mc.Name + " en HTB Labs...")
		payload, _ := json.Marshal(map[string]int{"machine_id": id})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/vm/spawn", bytes.NewReader(payload))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")

		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("no se pudo encender %s en HTB Labs: %w", mc.Name, err)
		}
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()

		var spawnResp struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(bodyBytes, &spawnResp)
		msg := strings.TrimSpace(spawnResp.Message)

		if resp.StatusCode >= 400 {
			if msg == "" {
				msg = fmt.Sprintf("HTTP %d al iniciar %s", resp.StatusCode, mc.Name)
			}
			return "", fmt.Errorf("HTB Labs: %s", msg)
		}
	}

	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		emit("Esperando IP asignada para " + mc.Name + " en HTB Labs...")
		ip, _, _, _ := FetchMachineTargetIPWithBase(client, base, mc)
		if ip != "" {
			return ip, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(pollInterval):
		}
	}

	return "", fmt.Errorf("HTB aún no asignó IP a %s; escríbela manualmente o pulsa [a] en unos segundos", mc.Name)
}
