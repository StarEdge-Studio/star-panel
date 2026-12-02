package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/staredge-studio/star-panel/internal/database"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

type DetectedRuntime struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Mode      string `json:"mode"`
	Endpoint  string `json:"endpoint"`
	Binary    string `json:"binary"`
	Version   string `json:"version"`
	Rootless  bool   `json:"rootless"`
	UseSudo   bool   `json:"use_sudo"`
	Error     string `json:"error"`
}

func candidateSockets(rtName, custom string) []string {
	var paths []string
	if custom != "" {
		paths = append(paths, strings.TrimPrefix(custom, "unix://"))
	}
	if runtime.GOOS != "windows" {
		uid := os.Getuid()
		xdg := os.Getenv("XDG_RUNTIME_DIR")
		if xdg == "" {
			xdg = fmt.Sprintf("/run/user/%d", uid)
		}
		if rtName == "docker" {
			paths = append(paths, "/var/run/docker.sock", xdg+"/docker.sock")
		} else if rtName == "podman" {
			paths = append(paths, xdg+"/podman/podman.sock", "/run/podman/podman.sock")
		}
	}
	return paths
}

func newUnixSocketClient(sockPath string, timeout time.Duration) *http.Client {
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sockPath)
		},
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

func probeUnixSocket(sockPath string) (bool, string) {
	if _, err := os.Stat(sockPath); err != nil {
		return false, ""
	}
	client := newUnixSocketClient(sockPath, 2*time.Second)
	resp, err := client.Get("http://localhost/version")
	if err != nil {
		return false, ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return false, ""
	}
	var data map[string]any
	if json.NewDecoder(resp.Body).Decode(&data) == nil {
		return true, strVal(data["Version"])
	}
	return true, ""
}

func probeContainerCLI(binary string, sudoCtx *sudo.Context) (ok bool, ver, detail string, usedSudo bool) {
	resolved, err := exec.LookPath(binary)
	if err != nil || resolved == "" {
		return false, "", fmt.Sprintf("'%s' binary not found in PATH", binary), false
	}

	tryRun := func(withSudo bool) (bool, string, string) {
		var ctx *sudo.Context
		if withSudo {
			ctx = sudoCtx
		}
		vRes := sudo.RunPrivileged([]string{resolved, "version", "--format", "{{.Client.Version}}"}, ctx, "", nil, 4*time.Second)
		v := strings.TrimSpace(vRes.Stdout)
		fmtArg := "{{.ServerVersion}}"
		if binary == "podman" {
			fmtArg = "{{.Host.Security.Rootless}}"
		}
		iRes := sudo.RunPrivileged([]string{resolved, "info", "--format", fmtArg}, ctx, "", nil, 5*time.Second)
		if iRes.ExitCode == 0 {
			if v == "" {
				v = strings.TrimSpace(iRes.Stdout)
			}
			return true, v, resolved
		}
		errMsg := strings.TrimSpace(iRes.Stderr)
		if errMsg == "" {
			errMsg = strings.TrimSpace(iRes.Stdout)
		}
		if errMsg == "" {
			errMsg = "Engine daemon unreachable"
		}
		if lines := strings.Split(errMsg, "\n"); len(lines) > 0 {
			errMsg = lines[0]
		}
		return false, v, errMsg
	}

	if ok1, v1, d1 := tryRun(false); ok1 {
		return true, v1, d1, false
	} else {
		if sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
			if ok2, v2, d2 := tryRun(true); ok2 {
				return true, v2, d2, true
			} else {
				if v2 == "" {
					v2 = v1
				}
				return false, v2, d2, false
			}
		}
		return false, v1, d1, false
	}
}

func DetectContainerRuntimes(db *database.Database, sudoCtx *sudo.Context) []DetectedRuntime {
	s := db.GetAllSettings(false)
	dockerCustom := strings.TrimSpace(strVal(s["docker_socket"]))
	podmanCustom := strings.TrimSpace(strVal(s["podman_socket"]))

	pairs := [][2]string{{"docker", dockerCustom}, {"podman", podmanCustom}}
	runtimes := make([]DetectedRuntime, 0, 2)

	for _, pair := range pairs {
		name, custom := pair[0], pair[1]
		binPath, _ := exec.LookPath(name)
		foundSock := ""
		ver := ""
		for _, cand := range candidateSockets(name, custom) {
			if ok, v := probeUnixSocket(cand); ok {
				foundSock = cand
				ver = v
				break
			}
		}
		if foundSock != "" {
			runtimes = append(runtimes, DetectedRuntime{
				Name:      name,
				Available: true,
				Mode:      "socket",
				Endpoint:  "unix://" + foundSock,
				Binary:    binPath,
				Version:   ver,
				Rootless:  strings.Contains(foundSock, "/run/user/"),
			})
			continue
		}

		cliOK, cliVer, cliInfo, usedSudo := probeContainerCLI(name, sudoCtx)
		if cliOK {
			prefix := "cli:"
			if usedSudo {
				prefix = "sudo:"
			}
			runtimes = append(runtimes, DetectedRuntime{
				Name:      name,
				Available: true,
				Mode:      "cli",
				Endpoint:  prefix + cliInfo,
				Binary:    cliInfo,
				Version:   cliVer,
				Rootless:  name == "podman" && !usedSudo && runtime.GOOS != "windows" && !sudo.IsRunningAsRoot(),
				UseSudo:   usedSudo,
			})
		} else {
			runtimes = append(runtimes, DetectedRuntime{
				Name:      name,
				Available: false,
				Mode:      "none",
				Endpoint:  "",
				Binary:    binPath,
				Version:   cliVer,
				Error:     cliInfo,
			})
		}
	}
	return runtimes
}

func socketRequest(rt DetectedRuntime, method, path string, query url.Values, timeout time.Duration) (int, []byte, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	sock := strings.TrimPrefix(rt.Endpoint, "unix://")
	client := newUnixSocketClient(sock, timeout)
	fullURL := "http://localhost" + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}
	req, err := http.NewRequest(method, fullURL, nil)
	if err != nil {
		return 0, nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, body, err
}

func runContainerCLI(rt DetectedRuntime, args []string, sudoCtx *sudo.Context, timeout time.Duration) sudo.CmdResult {
	bin := rt.Binary
	if bin == "" {
		bin = rt.Name
	}
	cmd := append([]string{bin}, args...)
	var ctx *sudo.Context
	if rt.UseSudo {
		ctx = sudoCtx
	}
	return sudo.RunPrivileged(cmd, ctx, "", nil, timeout)
}

func parseJSONLines(text string) []map[string]any {
	stripped := strings.TrimSpace(text)
	if stripped == "" {
		return []map[string]any{}
	}
	if strings.HasPrefix(stripped, "[") {
		var arr []map[string]any
		if json.Unmarshal([]byte(stripped), &arr) == nil {
			return arr
		}
	}
	out := make([]map[string]any, 0)
	for _, line := range strings.Split(stripped, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) == nil {
			out = append(out, obj)
		}
	}
	return out
}

func normalizePortsFromAPI(raw any) []map[string]string {
	out := make([]map[string]string, 0)
	arr, ok := raw.([]any)
	if !ok {
		return out
	}
	for _, item := range arr {
		p, ok := item.(map[string]any)
		if !ok {
			continue
		}
		cport := strVal(p["PrivatePort"])
		if cport == "" {
			cport = strVal(p["container_port"])
		}
		hport := strVal(p["PublicPort"])
		if hport == "" {
			hport = strVal(p["host_port"])
		}
		hip := strVal(p["IP"])
		if hip == "" {
			hip = strVal(p["host_ip"])
		}
		proto := strVal(p["Type"])
		if proto == "" {
			proto = strVal(p["protocol"])
		}
		if proto == "" {
			proto = "tcp"
		}
		if cport != "" {
			out = append(out, map[string]string{"host_ip": hip, "host_port": hport, "container_port": cport, "proto": proto})
		}
	}
	return out
}

func normalizePortsFromStr(portsStr string) []map[string]string {
	out := make([]map[string]string, 0)
	if strings.TrimSpace(portsStr) == "" {
		return out
	}
	for _, part := range strings.Split(portsStr, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if left, right, ok := strings.Cut(part, "->"); ok {
			cport, proto, _ := strings.Cut(right, "/")
			if proto == "" {
				proto = "tcp"
			}
			hip, hport := "", left
			if idx := strings.LastIndex(left, ":"); idx >= 0 {
				hip = left[:idx]
				hport = left[idx+1:]
			}
			out = append(out, map[string]string{"host_ip": hip, "host_port": hport, "container_port": cport, "proto": proto})
		} else {
			cport, proto, _ := strings.Cut(part, "/")
			if proto == "" {
				proto = "tcp"
			}
			out = append(out, map[string]string{"host_ip": "", "host_port": "", "container_port": cport, "proto": proto})
		}
	}
	return out
}

func shortStr(s string, maxLen int) string {
	if len(s) > maxLen {
		return s[:maxLen]
	}
	return s
}

func listContainersForRuntime(rt DetectedRuntime, sudoCtx *sudo.Context) []map[string]any {
	if !rt.Available {
		return []map[string]any{}
	}
	containers := make([]map[string]any, 0)
	if rt.Mode == "socket" {
		code, body, err := socketRequest(rt, http.MethodGet, "/containers/json", url.Values{"all": {"true"}}, 15*time.Second)
		if err != nil || code != 200 {
			return containers
		}
		var rawList []map[string]any
		if json.Unmarshal(body, &rawList) != nil {
			return containers
		}
		for _, c := range rawList {
			fullID := strVal(c["Id"])
			name := shortStr(fullID, 12)
			if names := stringSliceVal(c["Names"]); len(names) > 0 {
				name = strings.TrimLeft(names[0], "/")
			}
			labels := map[string]string{}
			if rawL, ok := c["Labels"].(map[string]any); ok {
				for k, v := range rawL {
					labels[k] = strVal(v)
				}
			}
			composeProj := labels["com.docker.compose.project"]
			if composeProj == "" {
				composeProj = labels["io.podman.compose.project"]
			}
			nets := make([]string, 0)
			if ns, ok := c["NetworkSettings"].(map[string]any); ok {
				if nm, ok := ns["Networks"].(map[string]any); ok {
					for k := range nm {
						nets = append(nets, k)
					}
				}
			}
			containers = append(containers, map[string]any{
				"id":              shortStr(fullID, 12),
				"full_id":         fullID,
				"name":            name,
				"image":           strVal(c["Image"]),
				"runtime":         rt.Name,
				"state":           strings.ToLower(strVal(c["State"])),
				"status":          strVal(c["Status"]),
				"created":         intVal(c["Created"], 0),
				"ports":           normalizePortsFromAPI(c["Ports"]),
				"compose_project": composeProj,
				"networks":        nets,
				"labels":          labels,
			})
		}
		return containers
	}

	res := runContainerCLI(rt, []string{"ps", "-a", "--format", "json"}, sudoCtx, 30*time.Second)
	if res.ExitCode != 0 {
		return containers
	}
	for _, c := range parseJSONLines(res.Stdout) {
		cid := strVal(c["ID"])
		if cid == "" {
			cid = strVal(c["Id"])
		}
		name := shortStr(cid, 12)
		if ns := stringSliceVal(c["Names"]); len(ns) > 0 {
			name = strings.TrimLeft(ns[0], "/")
		} else if s := strVal(c["Names"]); s != "" {
			name = strings.TrimLeft(s, "/")
		}

		labels := map[string]string{}
		switch rawL := c["Labels"].(type) {
		case string:
			for _, kv := range strings.Split(rawL, ",") {
				if k, v, ok := strings.Cut(kv, "="); ok {
					labels[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			}
		case map[string]any:
			for k, v := range rawL {
				labels[k] = strVal(v)
			}
		}

		var ports []map[string]string
		if _, isArr := c["Ports"].([]any); isArr {
			ports = normalizePortsFromAPI(c["Ports"])
		} else {
			ports = normalizePortsFromStr(strVal(c["Ports"]))
		}

		nets := make([]string, 0)
		switch rawN := c["Networks"].(type) {
		case string:
			for _, n := range strings.Split(rawN, ",") {
				if s := strings.TrimSpace(n); s != "" {
					nets = append(nets, s)
				}
			}
		default:
			nets = stringSliceVal(rawN)
		}

		composeProj := labels["com.docker.compose.project"]
		if composeProj == "" {
			composeProj = labels["io.podman.compose.project"]
		}
		state := strings.ToLower(strVal(c["State"]))
		status := strVal(c["Status"])
		if status == "" {
			status = state
		}
		created := c["CreatedAt"]
		if created == nil {
			created = c["Created"]
		}
		if created == nil {
			created = ""
		}

		containers = append(containers, map[string]any{
			"id":              shortStr(cid, 12),
			"full_id":         cid,
			"name":            name,
			"image":           strVal(c["Image"]),
			"runtime":         rt.Name,
			"state":           state,
			"status":          status,
			"created":         created,
			"ports":           ports,
			"compose_project": composeProj,
			"networks":        nets,
			"labels":          labels,
		})
	}
	return containers
}

func ListAllContainers(db *database.Database, runtimeFilter string, sudoCtx *sudo.Context) map[string]any {
	runtimes := DetectContainerRuntimes(db, sudoCtx)
	items := make([]map[string]any, 0)
	for _, rt := range runtimes {
		if runtimeFilter != "" && runtimeFilter != "all" && rt.Name != runtimeFilter {
			continue
		}
		if rt.Available {
			items = append(items, listContainersForRuntime(rt, sudoCtx)...)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		ri := strVal(items[i]["state"]) == "running"
		rj := strVal(items[j]["state"]) == "running"
		if ri != rj {
			return ri
		}
		return strings.ToLower(strVal(items[i]["name"])) < strings.ToLower(strVal(items[j]["name"]))
	})
	return map[string]any{"runtimes": runtimes, "containers": items}
}

func getRuntimeByName(db *database.Database, rtName string, sudoCtx *sudo.Context) (DetectedRuntime, error) {
	for _, rt := range DetectContainerRuntimes(db, sudoCtx) {
		if rt.Name == rtName && rt.Available {
			return rt, nil
		}
	}
	return DetectedRuntime{}, fmt.Errorf("Container runtime '%s' is not available on this host", rtName)
}

func ContainerAction(db *database.Database, rtName, containerID, action string, force bool, sudoCtx *sudo.Context) (map[string]any, error) {
	rt, err := getRuntimeByName(db, rtName, sudoCtx)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{"start": true, "stop": true, "restart": true, "pause": true, "unpause": true, "remove": true}
	if !allowed[action] {
		return nil, fmt.Errorf("Unsupported action: %s", action)
	}
	if rt.Mode == "socket" {
		var code int
		var body []byte
		if action == "remove" {
			f := "false"
			if force {
				f = "true"
			}
			code, body, err = socketRequest(rt, http.MethodDelete, "/containers/"+containerID, url.Values{"force": {f}}, 30*time.Second)
		} else {
			code, body, err = socketRequest(rt, http.MethodPost, fmt.Sprintf("/containers/%s/%s", containerID, action), nil, 30*time.Second)
		}
		if err != nil {
			return nil, err
		}
		if code != 200 && code != 204 && code != 304 {
			msg := strings.TrimSpace(string(body))
			if msg == "" {
				msg = fmt.Sprintf("Runtime returned HTTP %d", code)
			}
			return nil, errors.New(msg)
		}
		return map[string]any{"ok": true, "runtime": rt.Name, "container": containerID, "action": action}, nil
	}

	var args []string
	if action == "remove" {
		if force {
			args = []string{"rm", "-f", containerID}
		} else {
			args = []string{"rm", containerID}
		}
	} else {
		args = []string{action, containerID}
	}
	res := runContainerCLI(rt, args, sudoCtx, 30*time.Second)
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		return nil, errors.New(msg)
	}
	return map[string]any{"ok": true, "runtime": rt.Name, "container": containerID, "action": action}, nil
}

func InspectContainer(db *database.Database, rtName, containerID string, sudoCtx *sudo.Context) (any, error) {
	rt, err := getRuntimeByName(db, rtName, sudoCtx)
	if err != nil {
		return nil, err
	}
	if rt.Mode == "socket" {
		code, body, err := socketRequest(rt, http.MethodGet, fmt.Sprintf("/containers/%s/json", containerID), nil, 15*time.Second)
		if err != nil {
			return nil, err
		}
		if code != 200 {
			return nil, errors.New(string(body))
		}
		var out any
		_ = json.Unmarshal(body, &out)
		return out, nil
	}
	res := runContainerCLI(rt, []string{"inspect", containerID}, sudoCtx, 15*time.Second)
	if res.ExitCode != 0 {
		return nil, errors.New(strings.TrimSpace(res.Stderr))
	}
	var arr []any
	if json.Unmarshal([]byte(res.Stdout), &arr) == nil && len(arr) > 0 {
		return arr[0], nil
	}
	var obj any
	_ = json.Unmarshal([]byte(res.Stdout), &obj)
	return obj, nil
}

func demuxDockerLogs(raw []byte) string {
	if len(raw) >= 8 && (raw[0] == 0 || raw[0] == 1 || raw[0] == 2) && raw[1] == 0 && raw[2] == 0 && raw[3] == 0 {
		var out bytes.Buffer
		for i := 0; i+8 <= len(raw); {
			sz := int(binary.BigEndian.Uint32(raw[i+4 : i+8]))
			i += 8
			end := i + sz
			if end > len(raw) {
				end = len(raw)
			}
			out.Write(raw[i:end])
			i = end
		}
		return out.String()
	}
	return string(raw)
}

func GetContainerLogs(db *database.Database, rtName, containerID string, tail int, timestamps bool, sudoCtx *sudo.Context) (string, error) {
	rt, err := getRuntimeByName(db, rtName, sudoCtx)
	if err != nil {
		return "", err
	}
	if rt.Binary != "" {
		args := []string{"logs", "--tail", strconv.Itoa(tail)}
		if timestamps {
			args = append(args, "--timestamps")
		}
		args = append(args, containerID)
		res := runContainerCLI(rt, args, sudoCtx, 15*time.Second)
		return res.Stdout + res.Stderr, nil
	}
	tsStr := "false"
	if timestamps {
		tsStr = "true"
	}
	_, body, err := socketRequest(rt, http.MethodGet, fmt.Sprintf("/containers/%s/logs", containerID), url.Values{
		"stdout": {"true"}, "stderr": {"true"}, "tail": {strconv.Itoa(tail)}, "timestamps": {tsStr},
	}, 15*time.Second)
	if err != nil {
		return "", err
	}
	return demuxDockerLogs(body), nil
}

func CreateAndRunContainer(db *database.Database, payload map[string]any, sudoCtx *sudo.Context) (map[string]any, error) {
	rtName := strVal(payload["runtime"])
	if rtName == "" {
		rtName = "docker"
	}
	rt, err := getRuntimeByName(db, rtName, sudoCtx)
	if err != nil {
		return nil, err
	}
	image := strings.TrimSpace(strVal(payload["image"]))
	if image == "" {
		return nil, errors.New("Container image is required")
	}
	if rt.Binary == "" {
		return nil, fmt.Errorf("Creating containers requires the '%s' CLI binary on the host", rt.Name)
	}
	args := []string{"run", "-d"}
	if name := strings.TrimSpace(strVal(payload["name"])); name != "" {
		args = append(args, "--name", name)
	}
	rp := strings.TrimSpace(strVal(payload["restart_policy"]))
	if rp == "" {
		rp = "unless-stopped"
	}
	if rp != "no" {
		args = append(args, "--restart", rp)
	}
	if netName := strings.TrimSpace(strVal(payload["network"])); netName != "" {
		args = append(args, "--network", netName)
	}
	for _, p := range trimSlice(stringSliceVal(payload["ports"])) {
		args = append(args, "-p", p)
	}
	for _, e := range trimSlice(stringSliceVal(payload["env"])) {
		args = append(args, "-e", e)
	}
	for _, v := range trimSlice(stringSliceVal(payload["volumes"])) {
		args = append(args, "-v", v)
	}
	args = append(args, image)
	if cmdStr := strings.TrimSpace(strVal(payload["command"])); cmdStr != "" {
		args = append(args, splitCaddyTokens(cmdStr)...)
	}
	res := runContainerCLI(rt, args, sudoCtx, 120*time.Second)
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		return nil, errors.New(msg)
	}
	return map[string]any{"ok": true, "id": shortStr(strings.TrimSpace(res.Stdout), 12), "runtime": rt.Name}, nil
}

func ListAllImages(db *database.Database, runtimeFilter string, sudoCtx *sudo.Context) map[string]any {
	runtimes := DetectContainerRuntimes(db, sudoCtx)
	images := make([]map[string]any, 0)
	for _, rt := range runtimes {
		if !rt.Available || (runtimeFilter != "" && runtimeFilter != "all" && rt.Name != runtimeFilter) {
			continue
		}
		if rt.Mode == "socket" {
			code, body, err := socketRequest(rt, http.MethodGet, "/images/json", nil, 15*time.Second)
			if err == nil && code == 200 {
				var raw []map[string]any
				if json.Unmarshal(body, &raw) == nil {
					for _, img := range raw {
						tags := stringSliceVal(img["RepoTags"])
						if len(tags) == 0 {
							tags = []string{"<none>:<none>"}
						}
						images = append(images, map[string]any{
							"id":      shortStr(strVal(img["Id"]), 19),
							"tags":    tags,
							"size":    intVal(img["Size"], 0),
							"created": img["Created"],
							"runtime": rt.Name,
						})
					}
				}
			}
		} else {
			res := runContainerCLI(rt, []string{"images", "--format", "json"}, sudoCtx, 15*time.Second)
			if res.ExitCode == 0 {
				for _, img := range parseJSONLines(res.Stdout) {
					tags := stringSliceVal(img["Names"])
					if len(tags) == 0 {
						tags = stringSliceVal(img["RepoTags"])
					}
					if len(tags) == 0 {
						repo := strVal(img["Repository"])
						if repo == "" {
							repo = "<none>"
						}
						tag := strVal(img["Tag"])
						if tag == "" {
							tag = "<none>"
						}
						tags = []string{repo + ":" + tag}
					}
					id := strVal(img["ID"])
					if id == "" {
						id = strVal(img["Id"])
					}
					created := img["CreatedAt"]
					if created == nil {
						created = img["Created"]
					}
					images = append(images, map[string]any{
						"id":      shortStr(id, 19),
						"tags":    tags,
						"size":    img["Size"],
						"created": created,
						"runtime": rt.Name,
					})
				}
			}
		}
	}
	return map[string]any{"images": images}
}

func PullImage(db *database.Database, rtName, image string, sudoCtx *sudo.Context) (map[string]any, error) {
	rt, err := getRuntimeByName(db, rtName, sudoCtx)
	if err != nil {
		return nil, err
	}
	if rt.Binary != "" {
		res := runContainerCLI(rt, []string{"pull", image}, sudoCtx, 300*time.Second)
		if res.ExitCode != 0 {
			msg := strings.TrimSpace(res.Stderr)
			if msg == "" {
				msg = strings.TrimSpace(res.Stdout)
			}
			return nil, errors.New(msg)
		}
		out := strings.TrimSpace(res.Stdout)
		if out == "" {
			out = strings.TrimSpace(res.Stderr)
		}
		return map[string]any{"ok": true, "output": out}, nil
	}
	code, body, err := socketRequest(rt, http.MethodPost, "/images/create", url.Values{"fromImage": {image}}, 300*time.Second)
	if err != nil {
		return nil, err
	}
	if code != 200 {
		return nil, errors.New(string(body))
	}
	out := string(body)
	if len(out) > 1000 {
		out = out[len(out)-1000:]
	}
	return map[string]any{"ok": true, "output": out}, nil
}

func RemoveImage(db *database.Database, rtName, imageID string, force bool, sudoCtx *sudo.Context) (map[string]any, error) {
	rt, err := getRuntimeByName(db, rtName, sudoCtx)
	if err != nil {
		return nil, err
	}
	if rt.Mode == "socket" {
		f := "false"
		if force {
			f = "true"
		}
		code, body, err := socketRequest(rt, http.MethodDelete, "/images/"+imageID, url.Values{"force": {f}}, 30*time.Second)
		if err != nil {
			return nil, err
		}
		if code != 200 && code != 204 {
			return nil, errors.New(string(body))
		}
		return map[string]any{"ok": true}, nil
	}
	args := []string{"rmi", imageID}
	if force {
		args = []string{"rmi", "-f", imageID}
	}
	res := runContainerCLI(rt, args, sudoCtx, 30*time.Second)
	if res.ExitCode != 0 {
		return nil, errors.New(strings.TrimSpace(res.Stderr))
	}
	return map[string]any{"ok": true}, nil
}

func ListNetworksAndVolumes(db *database.Database, runtimeFilter string, sudoCtx *sudo.Context) map[string]any {
	runtimes := DetectContainerRuntimes(db, sudoCtx)
	networks := make([]map[string]any, 0)
	volumes := make([]map[string]any, 0)
	for _, rt := range runtimes {
		if !rt.Available || (runtimeFilter != "" && runtimeFilter != "all" && rt.Name != runtimeFilter) {
			continue
		}
		if rt.Mode == "socket" {
			if code, body, err := socketRequest(rt, http.MethodGet, "/networks", nil, 15*time.Second); err == nil && code == 200 {
				var list []map[string]any
				if json.Unmarshal(body, &list) == nil {
					for _, n := range list {
						networks = append(networks, map[string]any{
							"id":      shortStr(strVal(n["Id"]), 12),
							"name":    strVal(n["Name"]),
							"driver":  strVal(n["Driver"]),
							"scope":   strVal(n["Scope"]),
							"runtime": rt.Name,
						})
					}
				}
			}
			if code, body, err := socketRequest(rt, http.MethodGet, "/volumes", nil, 15*time.Second); err == nil && code == 200 {
				var obj map[string]any
				if json.Unmarshal(body, &obj) == nil {
					if rawV, ok := obj["Volumes"].([]any); ok {
						for _, item := range rawV {
							if v, ok := item.(map[string]any); ok {
								volumes = append(volumes, map[string]any{
									"name":       strVal(v["Name"]),
									"driver":     strVal(v["Driver"]),
									"mountpoint": strVal(v["Mountpoint"]),
									"runtime":    rt.Name,
								})
							}
						}
					}
				}
			}
		} else {
			if res := runContainerCLI(rt, []string{"network", "ls", "--format", "json"}, sudoCtx, 15*time.Second); res.ExitCode == 0 {
				for _, n := range parseJSONLines(res.Stdout) {
					id := strVal(n["ID"])
					if id == "" {
						id = strVal(n["id"])
					}
					name := strVal(n["Name"])
					if name == "" {
						name = strVal(n["name"])
					}
					driver := strVal(n["Driver"])
					if driver == "" {
						driver = strVal(n["driver"])
					}
					networks = append(networks, map[string]any{
						"id": shortStr(id, 12), "name": name, "driver": driver, "scope": strVal(n["Scope"]), "runtime": rt.Name,
					})
				}
			}
			if res := runContainerCLI(rt, []string{"volume", "ls", "--format", "json"}, sudoCtx, 15*time.Second); res.ExitCode == 0 {
				for _, v := range parseJSONLines(res.Stdout) {
					volumes = append(volumes, map[string]any{
						"name": strVal(v["Name"]), "driver": strVal(v["Driver"]), "mountpoint": strVal(v["Mountpoint"]), "runtime": rt.Name,
					})
				}
			}
		}
	}
	return map[string]any{"networks": networks, "volumes": volumes}
}

func ListComposeStacks(db *database.Database, sudoCtx *sudo.Context) []map[string]any {
	data := ListAllContainers(db, "all", sudoCtx)
	containers := data["containers"].([]map[string]any)
	type stackKey struct{ proj, rt string }
	grouped := map[stackKey][]map[string]any{}
	var keys []stackKey
	for _, c := range containers {
		proj := strVal(c["compose_project"])
		if proj == "" {
			continue
		}
		k := stackKey{proj: proj, rt: strVal(c["runtime"])}
		if _, exists := grouped[k]; !exists {
			keys = append(keys, k)
		}
		grouped[k] = append(grouped[k], c)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].proj != keys[j].proj {
			return keys[i].proj < keys[j].proj
		}
		return keys[i].rt < keys[j].rt
	})
	stacks := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		members := grouped[k]
		running := 0
		for _, m := range members {
			if strVal(m["state"]) == "running" {
				running++
			}
		}
		stacks = append(stacks, map[string]any{
			"name":       k.proj,
			"runtime":    k.rt,
			"total":      len(members),
			"running":    running,
			"containers": members,
		})
	}
	return stacks
}

func StreamContainerLogsCmd(ctx context.Context, db *database.Database, rtName, containerID string, tail int, sudoCtx *sudo.Context) (*exec.Cmd, io.ReadCloser, error) {
	rt, err := getRuntimeByName(db, rtName, sudoCtx)
	if err != nil {
		return nil, nil, err
	}
	bin := rt.Binary
	if bin == "" {
		bin, _ = exec.LookPath(rtName)
	}
	if bin == "" {
		return nil, nil, fmt.Errorf("Live log streaming requires '%s' CLI binary", rtName)
	}
	var effSudo *sudo.Context
	if rt.UseSudo {
		effSudo = sudoCtx
	}
	return sudo.StartPrivilegedStream(ctx, []string{bin, "logs", "-f", "--tail", strconv.Itoa(tail), "--timestamps", containerID}, effSudo)
}
