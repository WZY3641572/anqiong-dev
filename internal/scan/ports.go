package scan

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type PortResult struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Open    bool   `json:"open"`
	Service string `json:"service"`
	Banner  string `json:"banner"`
	TLSSNI  string `json:"tls_sni,omitempty"`
}

var topPorts = []int{
	21, 22, 23, 25, 53, 67, 68, 69, 80, 81, 88, 110, 111, 135, 137, 138, 139, 143, 161, 162,
	389, 443, 445, 465, 500, 512, 513, 514, 515, 548, 554, 587, 631, 636, 873, 902, 989, 990,
	993, 995, 1025, 1080, 1099, 1433, 1521, 1723, 1883, 2049, 2083, 2086, 2087, 2095, 2096,
	2181, 2375, 2376, 3000, 3001, 3128, 3260, 3306, 3389, 3690, 4000, 4040, 4369, 4443, 4444,
	4505, 4506, 5000, 5001, 5432, 5555, 5601, 5672, 5900, 5984, 5985, 5986, 6000, 6379, 6443,
	7001, 7002, 7070, 7080, 7443, 8000, 8001, 8008, 8009, 8010, 8020, 8030, 8040, 8069, 8080,
	8081, 8082, 8083, 8085, 8086, 8088, 8090, 8161, 8180, 8200, 8300, 8443, 8500, 8520, 8787,
	8834, 8880, 8888, 8899, 8983, 9000, 9001, 9042, 9060, 9080, 9090, 9091, 9100, 9200, 9300,
	9418, 9443, 9500, 9981, 9999, 10000, 10001, 10250, 10255, 11211, 15672, 16379, 27017, 27018,
	28017, 50000, 50070, 50075, 50090, 61616,
}

func TopPorts() []int {
	out := make([]int, len(topPorts))
	copy(out, topPorts)
	return out
}

func ParsePorts(spec string) ([]int, error) {
	spec = strings.TrimSpace(strings.ToLower(spec))
	if spec == "" || spec == "top" || spec == "top100" || spec == "default" {
		return TopPorts(), nil
	}
	if spec == "full" || spec == "all" || spec == "1-65535" {
		out := make([]int, 0, 65535)
		for p := 1; p <= 65535; p++ {
			out = append(out, p)
		}
		return out, nil
	}
	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			ab := strings.SplitN(part, "-", 2)
			start, err1 := strconv.Atoi(strings.TrimSpace(ab[0]))
			end, err2 := strconv.Atoi(strings.TrimSpace(ab[1]))
			if err1 != nil || err2 != nil || start < 1 || end > 65535 || start > end {
				return nil, fmt.Errorf("无效端口范围: %s", part)
			}
			for p := start; p <= end; p++ {
				if !seen[p] {
					seen[p] = true
					out = append(out, p)
				}
			}
			continue
		}
		p, err := strconv.Atoi(part)
		if err != nil || p < 1 || p > 65535 {
			return nil, fmt.Errorf("无效端口: %s", part)
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Ints(out)
	return out, nil
}

func portService(port int, banner string) string {
	known := map[int]string{
		21: "ftp", 22: "ssh", 23: "telnet", 25: "smtp", 53: "dns", 80: "http", 88: "kerberos",
		110: "pop3", 111: "rpcbind", 135: "msrpc", 139: "netbios", 143: "imap", 389: "ldap",
		443: "https", 445: "smb", 465: "smtps", 514: "syslog", 636: "ldaps", 873: "rsync",
		993: "imaps", 995: "pop3s", 1080: "socks", 1433: "mssql", 1521: "oracle", 2049: "nfs",
		2181: "zookeeper", 2375: "docker", 3000: "http", 3306: "mysql", 3389: "rdp", 5432: "postgres",
		5601: "kibana", 5672: "amqp", 5900: "vnc", 5984: "couchdb", 5985: "winrm", 6379: "redis",
		7001: "weblogic", 8000: "http", 8080: "http", 8081: "http", 8161: "activemq", 8443: "https",
		8500: "consul", 8888: "http", 9000: "http", 9090: "http", 9200: "elasticsearch", 9300: "elasticsearch",
		11211: "memcached", 15672: "rabbitmq", 27017: "mongodb",
	}
	lower := strings.ToLower(banner)
	switch {
	case strings.Contains(lower, "ssh-"):
		return "ssh"
	case strings.Contains(lower, "mysql"):
		return "mysql"
	case strings.Contains(lower, "redis"):
		return "redis"
	case strings.Contains(lower, "http/1.") || strings.Contains(lower, "http/2"):
		return "http"
	case strings.Contains(lower, "smtp"):
		return "smtp"
	case strings.Contains(lower, "ftp"):
		return "ftp"
	case strings.Contains(lower, "rdp"):
		return "rdp"
	}
	if s, ok := known[port]; ok {
		return s
	}
	return "unknown"
}

func ScanHost(ctx context.Context, host string, ports []int, timeout time.Duration, concurrency int, onOpen func(PortResult)) []PortResult {
	if concurrency <= 0 || concurrency > 512 {
		concurrency = 128
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	results := []PortResult{}
	var done atomic.Bool
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for port := range jobs {
				if done.Load() || ctx.Err() != nil {
					continue
				}
				addr := net.JoinHostPort(host, strconv.Itoa(port))
				conn, err := net.DialTimeout("tcp", addr, timeout)
				if err != nil {
					continue
				}
				res := PortResult{Host: host, Port: port, Open: true}
				_ = conn.SetReadDeadline(time.Now().Add(700 * time.Millisecond))
				buf := make([]byte, 1024)
				if n, err := conn.Read(buf); err == nil && n > 0 {
					res.Banner = sanitizeBanner(string(buf[:n]))
				}
				_ = conn.Close()
				res.Service = portService(port, res.Banner)
				mu.Lock()
				results = append(results, res)
				mu.Unlock()
				if onOpen != nil {
					onOpen(res)
				}
			}
		}()
	}
	for _, p := range ports {
		select {
		case <-ctx.Done():
			done.Store(true)
		case jobs <- p:
		}
		if done.Load() {
			break
		}
	}
	close(jobs)
	wg.Wait()
	sort.Slice(results, func(i, j int) bool { return results[i].Port < results[j].Port })
	return results
}

func sanitizeBanner(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == '\t' {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

func ExpandHosts(ctx context.Context, targets []string, max int) ([]string, error) {
	if max <= 0 {
		max = 64
	}
	seen := map[string]bool{}
	var out []string
	add := func(h string) {
		h = strings.TrimSpace(h)
		if h != "" && !seen[strings.ToLower(h)] {
			seen[strings.ToLower(h)] = true
			out = append(out, h)
		}
	}
	for _, raw := range targets {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		r, err := parseRule(raw)
		if err != nil {
			return nil, err
		}
		switch r.kind {
		case ruleHost:
			add(r.value)
		case ruleDomain:
			add(r.value)
		case ruleCIDR:
			ips, err := hostsInCIDR(r.ipnet, max)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				add(ip)
			}
		}
		if len(out) >= max {
			out = out[:max]
			return out, nil
		}
	}
	return out, nil
}

func hostsInCIDR(ipnet *net.IPNet, max int) ([]string, error) {
	ones, bits := ipnet.Mask.Size()
	if bits == 0 {
		return nil, fmt.Errorf("无效网段")
	}
	if bits-ones > 12 {
		return nil, fmt.Errorf("网段 %s 过大，请拆分为 /20 或更小范围", ipnet.String())
	}
	ip := ipnet.IP.Mask(ipnet.Mask)
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	var out []string
	for ipnet.Contains(ip) {
		out = append(out, ip.String())
		if len(out) >= max {
			break
		}
		for i := len(ip) - 1; i >= 0; i-- {
			ip[i]++
			if ip[i] != 0 {
				break
			}
		}
	}
	return out, nil
}
