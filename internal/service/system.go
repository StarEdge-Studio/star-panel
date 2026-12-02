package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/staredge-studio/star-panel/internal/sudo"
)

var pseudoFSTypes = map[string]bool{
	"tmpfs": true, "devtmpfs": true, "squashfs": true, "overlay": true,
	"proc": true, "sysfs": true, "cgroup": true, "cgroup2": true,
	"devpts": true, "mqueue": true, "hugetlbfs": true, "debugfs": true,
	"tracefs": true, "securityfs": true, "fusectl": true, "pstore": true,
	"autofs": true, "nsfs": true, "ramfs": true,
}

var (
	virtualPrefixes       = []string{"veth", "br-", "docker", "podman", "cni", "flannel", "cali", "virbr", "lxcbr", "lxdbr", "vxlan", "dummy", "kube", "tap", "vmnet", "vboxnet", "vethernet", "wsl"}
	tunnelPrefixes        = []string{"wg", "tailscale", "zt", "tun", "utun", "ppp", "wireguard", "warp", "mihomo", "singbox"}
	physicalEnPrefixes    = []string{"en", "eth", "em", "eno", "ens", "enp", "enx", "ethernet", "以太网"}
	physicalOtherPrefixes = []string{"wl", "wlan", "wlp", "bond", "team", "wi-fi", "wifi"}
)

func roundTo(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}

// TelemetryCollector tracks real-time metrics and a rolling 60-point history.
type TelemetryCollector struct {
	mu           sync.Mutex
	maxPoints    int
	history      []map[string]any
	lastTS       float64
	lastPoint    map[string]any
	lastNetRecv  uint64
	lastNetSent  uint64
	hasLastNet   bool
	lastDiskRead uint64
	lastDiskWr   uint64
	hasLastDisk  bool
}

var Telemetry = NewTelemetryCollector(60)

func NewTelemetryCollector(maxPoints int) *TelemetryCollector {
	tc := &TelemetryCollector{
		maxPoints: maxPoints,
		history:   make([]map[string]any, 0, maxPoints),
	}
	if counters, err := gnet.IOCounters(false); err == nil && len(counters) > 0 {
		tc.lastNetRecv = counters[0].BytesRecv
		tc.lastNetSent = counters[0].BytesSent
		tc.hasLastNet = true
	}
	if dm, err := disk.IOCounters(); err == nil && len(dm) > 0 {
		var r, w uint64
		for _, v := range dm {
			r += v.ReadBytes
			w += v.WriteBytes
		}
		tc.lastDiskRead = r
		tc.lastDiskWr = w
		tc.hasLastDisk = true
	}
	_, _ = cpu.Percent(0, true)
	return tc
}

func (tc *TelemetryCollector) Sample() map[string]any {
	tc.mu.Lock()
	defer tc.mu.Unlock()

	now := float64(time.Now().UnixNano()) / 1e9
	if tc.lastPoint != nil && (now-tc.lastTS) < 0.8 {
		return tc.lastPoint
	}
	dt := 1.0
	if tc.lastTS > 0 {
		dt = math.Max(now-tc.lastTS, 0.5)
	}

	perCPU, err := cpu.Percent(0, true)
	if err != nil || len(perCPU) == 0 {
		perCPU = []float64{0}
	}
	cpuSum := 0.0
	roundedCPU := make([]float64, len(perCPU))
	for i, v := range perCPU {
		roundedCPU[i] = roundTo(v, 1)
		cpuSum += v
	}
	cpuTotal := roundTo(cpuSum/float64(len(perCPU)), 1)

	vm, _ := mem.VirtualMemory()
	sw, _ := mem.SwapMemory()
	if vm == nil {
		vm = &mem.VirtualMemoryStat{}
	}
	if sw == nil {
		sw = &mem.SwapMemoryStat{}
	}

	var bytesRecv, bytesSent uint64
	var netRxRate, netTxRate float64
	if counters, err := gnet.IOCounters(false); err == nil && len(counters) > 0 {
		bytesRecv = counters[0].BytesRecv
		bytesSent = counters[0].BytesSent
		if tc.hasLastNet {
			if bytesRecv >= tc.lastNetRecv {
				netRxRate = float64(bytesRecv-tc.lastNetRecv) / dt
			}
			if bytesSent >= tc.lastNetSent {
				netTxRate = float64(bytesSent-tc.lastNetSent) / dt
			}
		}
		tc.lastNetRecv = bytesRecv
		tc.lastNetSent = bytesSent
		tc.hasLastNet = true
	}

	var diskReadRate, diskWriteRate float64
	if dm, err := disk.IOCounters(); err == nil && len(dm) > 0 {
		var r, w uint64
		for _, v := range dm {
			r += v.ReadBytes
			w += v.WriteBytes
		}
		if tc.hasLastDisk {
			if r >= tc.lastDiskRead {
				diskReadRate = float64(r-tc.lastDiskRead) / dt
			}
			if w >= tc.lastDiskWr {
				diskWriteRate = float64(w-tc.lastDiskWr) / dt
			}
		}
		tc.lastDiskRead = r
		tc.lastDiskWr = w
		tc.hasLastDisk = true
	}

	tc.lastTS = now

	var loadAvg []float64
	if avg, err := load.Avg(); err == nil && avg != nil && (runtime.GOOS != "windows" || avg.Load1 > 0) {
		loadAvg = []float64{roundTo(avg.Load1, 2), roundTo(avg.Load5, 2), roundTo(avg.Load15, 2)}
	} else {
		logical, _ := cpu.Counts(true)
		if logical <= 0 {
			logical = 1
		}
		est := roundTo((cpuTotal/100.0)*float64(logical), 2)
		loadAvg = []float64{est, est, est}
	}

	point := map[string]any{
		"ts":           roundTo(now, 2),
		"cpu_percent":  cpuTotal,
		"cpu_per_core": roundedCPU,
		"load_avg":     loadAvg,
		"memory": map[string]any{
			"total":        vm.Total,
			"used":         vm.Used,
			"available":    vm.Available,
			"percent":      roundTo(vm.UsedPercent, 1),
			"cached":       vm.Cached,
			"buffers":      vm.Buffers,
			"swap_total":   sw.Total,
			"swap_used":    sw.Used,
			"swap_percent": roundTo(sw.UsedPercent, 1),
		},
		"network": map[string]any{
			"rx_rate":    roundTo(netRxRate, 1),
			"tx_rate":    roundTo(netTxRate, 1),
			"bytes_recv": bytesRecv,
			"bytes_sent": bytesSent,
		},
		"disk_io": map[string]any{
			"read_rate":  roundTo(diskReadRate, 1),
			"write_rate": roundTo(diskWriteRate, 1),
		},
	}

	histItem := map[string]any{
		"ts":         point["ts"],
		"cpu":        cpuTotal,
		"mem":        roundTo(vm.UsedPercent, 1),
		"net_rx":     roundTo(netRxRate, 1),
		"net_tx":     roundTo(netTxRate, 1),
		"disk_read":  roundTo(diskReadRate, 1),
		"disk_write": roundTo(diskWriteRate, 1),
	}
	if len(tc.history) >= tc.maxPoints {
		tc.history = append(tc.history[1:], histItem)
	} else {
		tc.history = append(tc.history, histItem)
	}
	tc.lastPoint = point
	return point
}

func (tc *TelemetryCollector) GetHistory() []map[string]any {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	cp := make([]map[string]any, len(tc.history))
	copy(cp, tc.history)
	return cp
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// ClassifyInterface classifies a NIC as "physical", "tunnel", "virtual", or "loopback".
func ClassifyInterface(name string) string {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "lo" || strings.HasPrefix(low, "loopback") {
		return "loopback"
	}
	if hasAnyPrefix(low, virtualPrefixes) {
		return "virtual"
	}
	if hasAnyPrefix(low, tunnelPrefixes) {
		return "tunnel"
	}
	if runtime.GOOS == "linux" {
		sysDir := filepath.Join("/sys/class/net", name)
		if _, err := os.Stat(filepath.Join(sysDir, "device")); err == nil {
			return "physical"
		}
		if _, err := os.Stat(filepath.Join(sysDir, "bridge")); err == nil {
			return "virtual"
		}
		if strings.HasPrefix(low, "bond") || strings.HasPrefix(low, "team") {
			return "physical"
		}
		if _, err := os.Stat(sysDir); err == nil {
			return "virtual"
		}
	}
	if hasAnyPrefix(low, physicalEnPrefixes) || hasAnyPrefix(low, physicalOtherPrefixes) {
		return "physical"
	}
	if strings.Contains(low, "virtual") || strings.Contains(low, "hyper-v") ||
		strings.Contains(low, "vmware") || strings.Contains(low, "vbox") || strings.Contains(low, "bluetooth") {
		return "virtual"
	}
	return "physical"
}

func detectPrimaryIPs() ([]string, string) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{}, ""
	}
	type candidate struct {
		sortKey string
		iface   string
		ip      string
	}
	tiers := [4][]candidate{}

	for _, iface := range ifaces {
		kind := ClassifyInterface(iface.Name)
		if kind == "loopback" {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		var ipv4s []string
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			v4 := ip.To4()
			if v4 == nil {
				continue
			}
			s := v4.String()
			if strings.HasPrefix(s, "127.") || strings.HasPrefix(s, "169.254.") {
				continue
			}
			ipv4s = append(ipv4s, s)
		}
		if len(ipv4s) == 0 {
			continue
		}

		low := strings.ToLower(iface.Name)
		tier := 3
		if kind == "physical" {
			if hasAnyPrefix(low, physicalEnPrefixes) {
				tier = 0
			} else {
				tier = 1
			}
		} else if kind == "tunnel" {
			tier = 2
		}

		upKey := "1"
		if iface.Flags&net.FlagUp != 0 {
			upKey = "0"
		}
		for _, ip := range ipv4s {
			tiers[tier] = append(tiers[tier], candidate{
				sortKey: upKey + ":" + iface.Name,
				iface:   iface.Name,
				ip:      ip,
			})
		}
	}

	for t := 0; t < 4; t++ {
		if len(tiers[t]) == 0 {
			continue
		}
		sort.Slice(tiers[t], func(i, j int) bool {
			if tiers[t][i].sortKey != tiers[t][j].sortKey {
				return tiers[t][i].sortKey < tiers[t][j].sortKey
			}
			return tiers[t][i].ip < tiers[t][j].ip
		})
		primaryIface := tiers[t][0].iface
		seen := map[string]bool{}
		ips := make([]string, 0, len(tiers[t]))
		for _, c := range tiers[t] {
			if !seen[c.ip] {
				seen[c.ip] = true
				ips = append(ips, c.ip)
			}
		}
		return ips, primaryIface
	}
	return []string{}, ""
}

func detectOSPrettyName() string {
	if runtime.GOOS == "linux" {
		if raw, err := os.ReadFile("/etc/os-release"); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.HasPrefix(line, "PRETTY_NAME=") {
					return strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "PRETTY_NAME=")), `"`)
				}
			}
		}
	}
	if hi, err := host.Info(); err == nil && hi != nil {
		if hi.Platform != "" {
			return strings.TrimSpace(hi.Platform + " " + hi.PlatformVersion)
		}
	}
	return runtime.GOOS
}

func GetHostInfo() map[string]any {
	hi, _ := host.Info()
	hostname, _ := os.Hostname()
	var bootTime uint64
	var kernel, arch string
	if hi != nil {
		if hi.Hostname != "" {
			hostname = hi.Hostname
		}
		bootTime = hi.BootTime
		kernel = hi.KernelVersion
		arch = hi.KernelArch
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	uptime := int64(0)
	if bootTime > 0 {
		if diff := time.Now().Unix() - int64(bootTime); diff > 0 {
			uptime = diff
		}
	}

	physCores, _ := cpu.Counts(false)
	if physCores <= 0 {
		physCores = 1
	}
	logCores, _ := cpu.Counts(true)
	if logCores <= 0 {
		logCores = runtime.NumCPU()
	}
	var freqMHz float64
	if ci, err := cpu.Info(); err == nil && len(ci) > 0 {
		freqMHz = math.Round(ci[0].Mhz)
	}

	distro := DetectDistroAndPM()
	primaryIPs, primaryIface := detectPrimaryIPs()

	platName := runtime.GOOS
	if platName == "darwin" {
		platName = "darwin"
	}

	return map[string]any{
		"hostname":           hostname,
		"os":                 detectOSPrettyName(),
		"platform":           platName,
		"distro_family":      distro["family"],
		"package_manager":    distro["manager"],
		"kernel":             kernel,
		"arch":               arch,
		"python_version":     runtime.Version(),
		"runtime_version":    runtime.Version(),
		"cpu_cores_physical": physCores,
		"cpu_cores_logical":  logCores,
		"cpu_freq_mhz":       freqMHz,
		"boot_time":          float64(bootTime),
		"uptime_seconds":     uptime,
		"ip_addresses":       primaryIPs,
		"primary_interface":  primaryIface,
	}
}

func GetDiskPartitions() []map[string]any {
	out := make([]map[string]any, 0)
	parts, err := disk.Partitions(false)
	if err != nil {
		return out
	}
	seen := map[string]bool{}
	for _, p := range parts {
		if pseudoFSTypes[strings.ToLower(p.Fstype)] {
			continue
		}
		if seen[p.Mountpoint] {
			continue
		}
		seen[p.Mountpoint] = true
		usage, err := disk.Usage(p.Mountpoint)
		if err != nil || usage == nil || usage.Total == 0 {
			continue
		}
		out = append(out, map[string]any{
			"device":     p.Device,
			"mountpoint": p.Mountpoint,
			"fstype":     p.Fstype,
			"total":      usage.Total,
			"used":       usage.Used,
			"free":       usage.Free,
			"percent":    roundTo(usage.UsedPercent, 1),
		})
	}
	return out
}

func ListProcesses(search, sortBy string, limit int) []map[string]any {
	if limit <= 0 {
		limit = 150
	}
	procs, err := process.Processes()
	if err != nil {
		return []map[string]any{}
	}
	q := strings.ToLower(strings.TrimSpace(search))
	items := make([]map[string]any, 0, len(procs))
	ctx := context.Background()

	for _, p := range procs {
		name, err := p.NameWithContext(ctx)
		if err != nil {
			continue
		}
		cmdline, _ := p.CmdlineWithContext(ctx)
		if cmdline == "" {
			cmdline = name
		}
		username, _ := p.UsernameWithContext(ctx)
		pidStr := strconv.Itoa(int(p.Pid))
		if q != "" &&
			!strings.Contains(strings.ToLower(name), q) &&
			!strings.Contains(strings.ToLower(cmdline), q) &&
			!strings.Contains(pidStr, q) &&
			!strings.Contains(strings.ToLower(username), q) {
			continue
		}
		ppid, _ := p.PpidWithContext(ctx)
		statusSlice, _ := p.StatusWithContext(ctx)
		statusStr := ""
		if len(statusSlice) > 0 {
			statusStr = statusSlice[0]
		}
		cpuPct, _ := p.CPUPercentWithContext(ctx)
		memPct, _ := p.MemoryPercentWithContext(ctx)
		var rss uint64
		if mi, err := p.MemoryInfoWithContext(ctx); err == nil && mi != nil {
			rss = mi.RSS
		}
		createMs, _ := p.CreateTimeWithContext(ctx)
		if len(cmdline) > 400 {
			cmdline = cmdline[:400]
		}

		items = append(items, map[string]any{
			"pid":            p.Pid,
			"ppid":           ppid,
			"name":           name,
			"username":       username,
			"status":         statusStr,
			"cpu_percent":    roundTo(cpuPct, 1),
			"memory_percent": roundTo(float64(memPct), 2),
			"memory_rss":     rss,
			"cmdline":        cmdline,
			"create_time":    float64(createMs) / 1000.0,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		switch sortBy {
		case "memory":
			ri, rj := items[i]["memory_rss"].(uint64), items[j]["memory_rss"].(uint64)
			if ri != rj {
				return ri > rj
			}
			return items[i]["cpu_percent"].(float64) > items[j]["cpu_percent"].(float64)
		case "pid":
			return items[i]["pid"].(int32) < items[j]["pid"].(int32)
		case "name":
			return strings.ToLower(items[i]["name"].(string)) < strings.ToLower(items[j]["name"].(string))
		default: // cpu
			ci, cj := items[i]["cpu_percent"].(float64), items[j]["cpu_percent"].(float64)
			if ci != cj {
				return ci > cj
			}
			return items[i]["memory_rss"].(uint64) > items[j]["memory_rss"].(uint64)
		}
	})

	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

func SignalProcess(pid int, sigName string, sudoCtx *sudo.Context) (map[string]any, error) {
	if pid <= 1 || pid == os.Getpid() {
		return nil, errors.New("Refusing to signal init process or Star Panel itself")
	}
	sigUpper := strings.ToUpper(strings.TrimSpace(sigName))
	if sigUpper != "TERM" && sigUpper != "KILL" && sigUpper != "HUP" {
		sigUpper = "TERM"
	}

	pname := ""
	if p, err := process.NewProcess(int32(pid)); err == nil {
		pname, _ = p.Name()
	}

	err := sendOSSignal(pid, sigUpper)
	if err != nil {
		if sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
			res := sudo.RunPrivileged([]string{"kill", "-" + sigUpper, strconv.Itoa(pid)}, sudoCtx, "", nil, 5*time.Second)
			if res.ExitCode != 0 {
				msg := strings.TrimSpace(res.Stderr)
				if msg == "" {
					msg = strings.TrimSpace(res.Stdout)
				}
				if msg == "" {
					msg = "sudo kill failed"
				}
				return nil, errors.New(msg)
			}
		} else {
			return nil, err
		}
	}
	return map[string]any{"pid": pid, "name": pname, "signal": sigUpper}, nil
}

var ssPidRe = regexp.MustCompile(`"([^"]+)",pid=(\d+)`)

func listPortsViaSS(sudoCtx *sudo.Context) []map[string]any {
	if runtime.GOOS != "linux" {
		return nil
	}
	if _, err := exec.LookPath("ss"); err != nil {
		return nil
	}
	res := sudo.RunPrivileged([]string{"ss", "-tulpnH"}, sudoCtx, "", nil, 5*time.Second)
	if res.ExitCode != 0 {
		return nil
	}
	ports := make([]map[string]any, 0)
	seen := map[string]bool{}
	for _, line := range strings.Split(res.Stdout, "\n") {
		parts := strings.Fields(line)
		if len(parts) < 5 {
			continue
		}
		netid := strings.ToLower(parts[0])
		state := parts[1]
		local := parts[4]
		rest := ""
		if len(parts) > 6 {
			rest = strings.Join(parts[6:], " ")
		}

		var addr, portS string
		isV6 := false
		if strings.HasPrefix(local, "[") && strings.Contains(local, "]:") {
			idx := strings.LastIndex(local, "]:")
			addr = local[1:idx]
			portS = local[idx+2:]
			isV6 = true
		} else if idx := strings.LastIndex(local, ":"); idx >= 0 {
			addr = local[:idx]
			portS = local[idx+1:]
			isV6 = strings.Contains(addr, ":")
		} else {
			continue
		}
		portNum, err := strconv.Atoi(portS)
		if err != nil {
			continue
		}
		proto := "tcp"
		if strings.HasPrefix(netid, "tcp") {
			if isV6 {
				proto = "tcp6"
			}
		} else {
			proto = "udp"
			if isV6 {
				proto = "udp6"
			}
		}
		var pidVal any = nil
		pidKey := ""
		pname := ""
		if m := ssPidRe.FindStringSubmatch(rest); len(m) == 3 {
			pname = m[1]
			if pnum, err := strconv.Atoi(m[2]); err == nil {
				pidVal = pnum
				pidKey = m[2]
			}
		}
		key := fmt.Sprintf("%s|%s|%d|%s", proto, addr, portNum, pidKey)
		if seen[key] {
			continue
		}
		seen[key] = true
		st := state
		if st == "UNCONN" {
			st = "LISTEN"
		}
		ports = append(ports, map[string]any{
			"proto":   proto,
			"address": addr,
			"port":    portNum,
			"pid":     pidVal,
			"process": pname,
			"status":  st,
		})
	}
	sort.Slice(ports, func(i, j int) bool {
		pi, pj := ports[i]["port"].(int), ports[j]["port"].(int)
		if pi != pj {
			return pi < pj
		}
		return ports[i]["proto"].(string) < ports[j]["proto"].(string)
	})
	return ports
}

func ListListeningPorts(sudoCtx *sudo.Context) []map[string]any {
	if sudoCtx != nil && sudoCtx.Active {
		if ssPorts := listPortsViaSS(sudoCtx); ssPorts != nil {
			return ssPorts
		}
	}
	conns, err := gnet.Connections("inet")
	if err != nil {
		return []map[string]any{}
	}
	procNames := map[int32]string{}
	seen := map[string]bool{}
	ports := make([]map[string]any, 0)

	for _, c := range conns {
		isTCP := c.Type == 1 // SOCK_STREAM
		if isTCP && c.Status != "LISTEN" {
			continue
		}
		if c.Laddr.Port == 0 {
			continue
		}
		isV6 := c.Family == 10 || c.Family == 23 || c.Family == 30 || strings.Contains(c.Laddr.IP, ":")
		proto := "tcp"
		if isTCP {
			if isV6 {
				proto = "tcp6"
			}
		} else {
			proto = "udp"
			if isV6 {
				proto = "udp6"
			}
		}
		key := fmt.Sprintf("%s|%s|%d|%d", proto, c.Laddr.IP, c.Laddr.Port, c.Pid)
		if seen[key] {
			continue
		}
		seen[key] = true

		pname := ""
		var pidVal any = nil
		if c.Pid > 0 {
			pidVal = int(c.Pid)
			if cached, ok := procNames[c.Pid]; ok {
				pname = cached
			} else {
				if p, err := process.NewProcess(c.Pid); err == nil {
					pname, _ = p.Name()
				}
				procNames[c.Pid] = pname
			}
		}
		st := "LISTEN"
		if isTCP && c.Status != "" {
			st = c.Status
		}
		ports = append(ports, map[string]any{
			"proto":   proto,
			"address": c.Laddr.IP,
			"port":    int(c.Laddr.Port),
			"pid":     pidVal,
			"process": pname,
			"status":  st,
		})
	}
	sort.Slice(ports, func(i, j int) bool {
		pi, pj := ports[i]["port"].(int), ports[j]["port"].(int)
		if pi != pj {
			return pi < pj
		}
		return ports[i]["proto"].(string) < ports[j]["proto"].(string)
	})
	return ports
}

func ListNetworkInterfaces() []map[string]any {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []map[string]any{}
	}
	ioMap := map[string]gnet.IOCountersStat{}
	if counters, err := gnet.IOCounters(true); err == nil {
		for _, c := range counters {
			ioMap[c.Name] = c
		}
	}

	result := make([]map[string]any, 0, len(ifaces))
	for _, iface := range ifaces {
		ipv4 := make([]string, 0)
		ipv6 := make([]string, 0)
		if addrs, err := iface.Addrs(); err == nil {
			for _, a := range addrs {
				var ip net.IP
				switch v := a.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				if ip == nil {
					continue
				}
				if v4 := ip.To4(); v4 != nil {
					ipv4 = append(ipv4, v4.String())
				} else if len(ipv6) < 3 {
					ipv6 = append(ipv6, strings.Split(ip.String(), "%")[0])
				}
			}
		}
		kind := ClassifyInterface(iface.Name)
		io := ioMap[iface.Name]
		speedMbps := 0
		if runtime.GOOS == "linux" {
			if raw, err := os.ReadFile(filepath.Join("/sys/class/net", iface.Name, "speed")); err == nil {
				if spd, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && spd > 0 {
					speedMbps = spd
				}
			}
		}

		result = append(result, map[string]any{
			"name":         iface.Name,
			"kind":         kind,
			"is_virtual":   kind == "virtual" || kind == "loopback",
			"is_up":        iface.Flags&net.FlagUp != 0,
			"speed_mbps":   speedMbps,
			"mtu":          iface.MTU,
			"mac":          iface.HardwareAddr.String(),
			"ipv4":         ipv4,
			"ipv6":         ipv6,
			"bytes_recv":   io.BytesRecv,
			"bytes_sent":   io.BytesSent,
			"packets_recv": io.PacketsRecv,
			"packets_sent": io.PacketsSent,
			"errin":        io.Errin,
			"errout":       io.Errout,
		})
	}

	kindOrder := map[string]int{"physical": 0, "tunnel": 1, "virtual": 2, "loopback": 3}
	sort.Slice(result, func(i, j int) bool {
		ki, kj := kindOrder[result[i]["kind"].(string)], kindOrder[result[j]["kind"].(string)]
		if ki != kj {
			return ki < kj
		}
		ui, uj := result[i]["is_up"].(bool), result[j]["is_up"].(bool)
		if ui != uj {
			return ui
		}
		return result[i]["name"].(string) < result[j]["name"].(string)
	})
	return result
}

func GetFirewallStatus(sudoCtx *sudo.Context) map[string]any {
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("ufw"); err == nil {
			res := sudo.RunPrivileged([]string{"ufw", "status", "numbered"}, sudoCtx, "", nil, 5*time.Second)
			if res.ExitCode == 0 {
				active := strings.Contains(res.Stdout, "Status: active")
				rules := make([]map[string]any, 0)
				for _, line := range strings.Split(res.Stdout, "\n") {
					line = strings.TrimSpace(line)
					if strings.HasPrefix(line, "[") && strings.Contains(line, "]") {
						rid, rest, _ := strings.Cut(line, "]")
						rid = strings.TrimSpace(strings.TrimPrefix(rid, "["))
						rawParts := strings.Split(strings.TrimSpace(rest), "  ")
						var parts []string
						for _, p := range rawParts {
							if s := strings.TrimSpace(p); s != "" {
								parts = append(parts, s)
							}
						}
						toStr := strings.TrimSpace(rest)
						actionStr := ""
						fromStr := "Anywhere"
						if len(parts) > 0 {
							toStr = parts[0]
						}
						if len(parts) > 1 {
							actionStr = parts[1]
						}
						if len(parts) > 2 {
							fromStr = parts[2]
						}
						rules = append(rules, map[string]any{
							"id": rid, "to": toStr, "action": actionStr, "from": fromStr, "comment": "",
						})
					}
				}
				return map[string]any{"available": true, "backend": "ufw", "active": active, "raw": res.Stdout, "rules": rules}
			}
		}

		if _, err := exec.LookPath("firewall-cmd"); err == nil {
			state := sudo.RunPrivileged([]string{"firewall-cmd", "--state"}, sudoCtx, "", nil, 5*time.Second)
			active := state.ExitCode == 0 && strings.Contains(state.Stdout, "running")
			detail := sudo.RunPrivileged([]string{"firewall-cmd", "--list-all"}, sudoCtx, "", nil, 5*time.Second)
			rules := make([]map[string]any, 0)
			for _, line := range strings.Split(detail.Stdout, "\n") {
				ls := strings.TrimSpace(line)
				if strings.HasPrefix(ls, "ports:") {
					_, rest, _ := strings.Cut(ls, ":")
					for _, p := range strings.Fields(rest) {
						rules = append(rules, map[string]any{"id": p, "to": p, "action": "ALLOW IN", "from": "zone default", "comment": "firewalld port"})
					}
				} else if strings.HasPrefix(ls, "services:") {
					_, rest, _ := strings.Cut(ls, ":")
					for _, svc := range strings.Fields(rest) {
						rules = append(rules, map[string]any{"id": svc, "to": svc, "action": "ALLOW IN", "from": "zone default", "comment": "firewalld service"})
					}
				}
			}
			return map[string]any{"available": true, "backend": "firewalld", "active": active, "raw": detail.Stdout, "rules": rules}
		}

		if _, err := exec.LookPath("nft"); err == nil {
			res := sudo.RunPrivileged([]string{"nft", "list", "ruleset"}, sudoCtx, "", nil, 5*time.Second)
			if res.ExitCode == 0 {
				raw := strings.TrimSpace(res.Stdout)
				truncated := raw
				if len(truncated) > 8000 {
					truncated = truncated[:8000]
				}
				note := "nftables installed (empty ruleset)."
				if raw != "" {
					note = "nftables ruleset loaded."
				}
				return map[string]any{
					"available": true,
					"backend":   "nftables",
					"active":    raw != "",
					"raw":       truncated,
					"rules":     []any{},
					"note":      note,
				}
			}
			return map[string]any{
				"available": false,
				"backend":   "nftables",
				"active":    false,
				"reason":    "读取 nftables 规则需要 sudo 权限，请点击顶栏「sudo」提权后刷新。",
				"rules":     []any{},
			}
		}
	} else if runtime.GOOS == "windows" {
		res := sudo.RunPrivileged([]string{"netsh", "advfirewall", "show", "allprofiles", "state"}, nil, "", nil, 5*time.Second)
		if res.ExitCode == 0 {
			return map[string]any{
				"available": true,
				"backend":   "windows-defender-firewall",
				"active":    strings.Contains(strings.ToUpper(res.Stdout), "ON"),
				"raw":       res.Stdout,
				"rules":     []any{},
				"note":      "Read-only Windows Firewall status. On Linux, Star Panel auto-detects UFW, firewalld, and nftables.",
			}
		}
	}

	return map[string]any{
		"available": false,
		"backend":   "none",
		"active":    false,
		"reason":    "未检测到已启用的防火墙工具（ufw / firewalld / nftables）或当前权限不足（可开启 sudo 模式后重试）。",
		"rules":     []any{},
	}
}
