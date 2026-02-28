package srv

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ServerStats is the JSON-serializable stats payload.
type ServerStats struct {
	Timestamp string    `json:"timestamp"`
	Hostname  string    `json:"hostname"`
	Uptime    UptimeInfo `json:"uptime"`
	Load      LoadInfo   `json:"load"`
	CPU       CPUInfo    `json:"cpu"`
	Memory    MemInfo    `json:"memory"`
	Disk      []DiskInfo `json:"disk"`
	Network   []NetInfo  `json:"network"`
	Process   ProcInfo   `json:"process"`
	Go        GoInfo     `json:"go"`
}

type UptimeInfo struct {
	Seconds  float64 `json:"seconds"`
	Human    string  `json:"human"`
}

type LoadInfo struct {
	Load1  float64 `json:"load1"`
	Load5  float64 `json:"load5"`
	Load15 float64 `json:"load15"`
}

type CPUInfo struct {
	Cores     int     `json:"cores"`
	ModelName string  `json:"model_name"`
	UsagePct  float64 `json:"usage_pct"`
}

type MemInfo struct {
	TotalBytes     uint64  `json:"total_bytes"`
	UsedBytes      uint64  `json:"used_bytes"`
	AvailableBytes uint64  `json:"available_bytes"`
	UsedPct        float64 `json:"used_pct"`
	TotalHuman     string  `json:"total_human"`
	UsedHuman      string  `json:"used_human"`
	AvailableHuman string  `json:"available_human"`
}

type DiskInfo struct {
	Filesystem string  `json:"filesystem"`
	Mountpoint string  `json:"mountpoint"`
	TotalBytes uint64  `json:"total_bytes"`
	UsedBytes  uint64  `json:"used_bytes"`
	AvailBytes uint64  `json:"avail_bytes"`
	UsedPct    float64 `json:"used_pct"`
	TotalHuman string  `json:"total_human"`
	UsedHuman  string  `json:"used_human"`
	AvailHuman string  `json:"avail_human"`
}

type NetInfo struct {
	Iface   string `json:"iface"`
	RxBytes uint64 `json:"rx_bytes"`
	TxBytes uint64 `json:"tx_bytes"`
	RxHuman string `json:"rx_human"`
	TxHuman string `json:"tx_human"`
}

type ProcInfo struct {
	Total   int `json:"total"`
	Running int `json:"running"`
}

type GoInfo struct {
	Version     string `json:"version"`
	Goroutines  int    `json:"goroutines"`
	HeapAlloc   string `json:"heap_alloc"`
	HeapSys     string `json:"heap_sys"`
	NumGC       uint32 `json:"num_gc"`
}

func gatherStats(hostname string) ServerStats {
	now := time.Now()
	s := ServerStats{
		Timestamp: now.Format(time.RFC3339),
		Hostname:  hostname,
	}
	s.Uptime = readUptime()
	s.Load = readLoadAvg()
	s.CPU = readCPUInfo()
	s.Memory = readMemInfo()
	s.Disk = readDiskInfo()
	s.Network = readNetInfo()
	s.Process = readProcInfo()
	s.Go = readGoInfo()
	return s
}

func readUptime() UptimeInfo {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return UptimeInfo{}
	}
	fields := strings.Fields(string(data))
	if len(fields) < 1 {
		return UptimeInfo{}
	}
	secs, _ := strconv.ParseFloat(fields[0], 64)
	return UptimeInfo{
		Seconds: secs,
		Human:   humanDuration(time.Duration(secs) * time.Second),
	}
}

func readLoadAvg() LoadInfo {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return LoadInfo{}
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return LoadInfo{}
	}
	l1, _ := strconv.ParseFloat(fields[0], 64)
	l5, _ := strconv.ParseFloat(fields[1], 64)
	l15, _ := strconv.ParseFloat(fields[2], 64)
	return LoadInfo{Load1: l1, Load5: l5, Load15: l15}
}

func readCPUInfo() CPUInfo {
	info := CPUInfo{Cores: runtime.NumCPU()}
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return info
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "model name") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				info.ModelName = strings.TrimSpace(parts[1])
			}
			break
		}
	}
	// Read CPU usage from /proc/stat
	info.UsagePct = readCPUUsage()
	return info
}

func readCPUUsage() float64 {
	read := func() (idle, total uint64) {
		data, err := os.ReadFile("/proc/stat")
		if err != nil {
			return 0, 0
		}
		lines := strings.Split(string(data), "\n")
		for _, line := range lines {
			if strings.HasPrefix(line, "cpu ") {
				fields := strings.Fields(line)
				if len(fields) < 5 {
					return 0, 0
				}
				var t uint64
				for _, f := range fields[1:] {
					v, _ := strconv.ParseUint(f, 10, 64)
					t += v
				}
				idleVal, _ := strconv.ParseUint(fields[4], 10, 64)
				return idleVal, t
			}
		}
		return 0, 0
	}

	idle1, total1 := read()
	time.Sleep(200 * time.Millisecond)
	idle2, total2 := read()

	if total2 <= total1 {
		return 0
	}
	idleDelta := float64(idle2 - idle1)
	totalDelta := float64(total2 - total1)
	return math.Round((1.0-idleDelta/totalDelta)*1000) / 10
}

func readMemInfo() MemInfo {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return MemInfo{}
	}
	defer f.Close()

	vals := map[string]uint64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		valStr := strings.TrimSpace(parts[1])
		valStr = strings.TrimSuffix(valStr, " kB")
		v, _ := strconv.ParseUint(strings.TrimSpace(valStr), 10, 64)
		vals[key] = v * 1024 // convert kB to bytes
	}

	total := vals["MemTotal"]
	avail := vals["MemAvailable"]
	used := total - avail
	var pct float64
	if total > 0 {
		pct = math.Round(float64(used)/float64(total)*1000) / 10
	}
	return MemInfo{
		TotalBytes:     total,
		UsedBytes:      used,
		AvailableBytes: avail,
		UsedPct:        pct,
		TotalHuman:     humanBytes(total),
		UsedHuman:      humanBytes(used),
		AvailableHuman: humanBytes(avail),
	}
}

func readDiskInfo() []DiskInfo {
	data, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return nil
	}
	// Only show real filesystems
	var disks []DiskInfo
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		dev := fields[0]
		mount := fields[1]
		if !strings.HasPrefix(dev, "/dev/") {
			continue
		}
		if seen[dev] {
			continue
		}
		seen[dev] = true

		var stat syscallStatfs
		if err := statfs(mount, &stat); err != nil {
			continue
		}
		total := stat.Blocks * uint64(stat.Bsize)
		free := stat.Bavail * uint64(stat.Bsize)
		used := total - (stat.Bfree * uint64(stat.Bsize))
		var pct float64
		if total > 0 {
			pct = math.Round(float64(used)/float64(total)*1000) / 10
		}
		disks = append(disks, DiskInfo{
			Filesystem: dev,
			Mountpoint: mount,
			TotalBytes: total,
			UsedBytes:  used,
			AvailBytes: free,
			UsedPct:    pct,
			TotalHuman: humanBytes(total),
			UsedHuman:  humanBytes(used),
			AvailHuman: humanBytes(free),
		})
	}
	return disks
}

func readNetInfo() []NetInfo {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil
	}
	defer f.Close()

	var nets []NetInfo
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		iface := strings.TrimSpace(parts[0])
		if iface == "lo" {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) < 10 {
			continue
		}
		rx, _ := strconv.ParseUint(fields[0], 10, 64)
		tx, _ := strconv.ParseUint(fields[8], 10, 64)
		nets = append(nets, NetInfo{
			Iface:   iface,
			RxBytes: rx,
			TxBytes: tx,
			RxHuman: humanBytes(rx),
			TxHuman: humanBytes(tx),
		})
	}
	return nets
}

func readProcInfo() ProcInfo {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return ProcInfo{}
	}
	fields := strings.Fields(string(data))
	if len(fields) < 4 {
		return ProcInfo{}
	}
	// field[3] is "running/total"
	parts := strings.Split(fields[3], "/")
	if len(parts) != 2 {
		return ProcInfo{}
	}
	running, _ := strconv.Atoi(parts[0])
	total, _ := strconv.Atoi(parts[1])
	return ProcInfo{Total: total, Running: running}
}

func readGoInfo() GoInfo {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return GoInfo{
		Version:    runtime.Version(),
		Goroutines: runtime.NumGoroutine(),
		HeapAlloc:  humanBytes(m.HeapAlloc),
		HeapSys:    humanBytes(m.HeapSys),
		NumGC:      m.NumGC,
	}
}

// humanBytes formats bytes into a human-readable string.
func humanBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	return fmt.Sprintf("%.1f %s", float64(b)/float64(div), units[exp])
}

// humanDuration formats a duration into a readable string.
func humanDuration(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", minutes)
}

// requireAuth is middleware that checks for an authenticated user.
func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		email := strings.TrimSpace(r.Header.Get("X-ExeDev-Email"))
		if email == "" {
			http.Redirect(w, r, loginURLForRequest(r), http.StatusTemporaryRedirect)
			return
		}
		next(w, r)
	}
}

// HandleStatsAPI returns server stats as JSON.
func (s *Server) HandleStatsAPI(w http.ResponseWriter, r *http.Request) {
	stats := gatherStats(s.Hostname)
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(stats); err != nil {
		http.Error(w, `{"error":"encoding failed"}`, http.StatusInternalServerError)
	}
}

// publicBaseURL reconstructs the public-facing base URL from proxy headers.
func publicBaseURL(r *http.Request) string {
	scheme := r.Header.Get("X-Forwarded-Proto")
	if scheme == "" {
		scheme = "https"
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	return scheme + "://" + host
}

// HandleStatsPage renders the stats HTML page.
func (s *Server) HandleStatsPage(w http.ResponseWriter, r *http.Request) {
	userEmail := strings.TrimSpace(r.Header.Get("X-ExeDev-Email"))
	stats := gatherStats(s.Hostname)
	base := publicBaseURL(r)

	data := struct {
		UserEmail  string
		Stats      ServerStats
		LogoutURL  string
		PageURL    string
		CurlCmd    string
	}{
		UserEmail: userEmail,
		Stats:     stats,
		LogoutURL: "/__exe.dev/logout",
		PageURL:   base + "/stats",
		CurlCmd:   "curl -s " + base + "/api/stats | jq",
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.renderTemplate(w, "stats.html", data); err != nil {
		http.Error(w, "Failed to render page", http.StatusInternalServerError)
	}
}
