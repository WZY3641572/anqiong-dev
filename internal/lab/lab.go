package lab

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"anqiong/internal/config"
	"anqiong/internal/model"
	"anqiong/internal/store"
)

type Manager struct {
	cfg *config.Config
	st  *store.Store
}

func NewManager(cfg *config.Config, st *store.Store) *Manager {
	return &Manager{cfg: cfg, st: st}
}

func (m *Manager) Ensure() error {
	existing := map[string]string{}
	if list, err := m.st.ListLabScenarios(); err == nil {
		for _, s := range list {
			existing[s.ID] = s.Status
		}
	}
	for _, s := range scenarios() {
		workDir := filepath.Join(m.cfg.LabDir, s.ID)
		if err := os.MkdirAll(workDir, 0o750); err != nil {
			return err
		}
		s.WorkDir = workDir
		if s.Compose != "" {
			if err := os.WriteFile(filepath.Join(workDir, "compose.yaml"), []byte(s.Compose), 0o640); err != nil {
				return err
			}
		}
		for name, content := range s.files {
			filePath := filepath.Join(workDir, name)
			if err := os.MkdirAll(filepath.Dir(filePath), 0o750); err != nil {
				return err
			}
			if err := os.WriteFile(filePath, []byte(content), 0o640); err != nil {
				return err
			}
		}
		if status, ok := existing[s.ID]; ok && status != "" {
			s.Status = status
		}
		if s.Status == "" {
			s.Status = "stopped"
		}
		if err := m.st.UpsertLabScenario(&s.LabScenario); err != nil {
			return err
		}
	}
	return nil
}

type scenario struct {
	model.LabScenario
	files map[string]string
}

func scenarios() []scenario {
	webBasicCompose := `name: anqiong-web-basic
services:
  dvwa:
    image: vulnerables/web-dvwa
    container_name: anqiong-web-dvwa
    ports:
      - "127.0.0.1:18080:80"
    networks:
      - webnet
  juice:
    image: bkimminich/juice-shop
    container_name: anqiong-web-juice
    ports:
      - "127.0.0.1:13000:3000"
    networks:
      - webnet
networks:
  webnet:
    name: anqiong-web-basic
`
	dcChainCompose := `name: anqiong-dc-chain
services:
  dmz-web:
    image: vulnerables/web-dvwa
    container_name: anqiong-dmz-web
    ports:
      - "127.0.0.1:18081:80"
    networks:
      - dmz
  jump:
    image: linuxserver/openssh-server
    container_name: anqiong-jump
    environment:
      PUID: "1000"
      PGID: "1000"
      TZ: Asia/Shanghai
      PASSWORD_ACCESS: "true"
      USER_NAME: admin
      USER_PASSWORD: admin123
      SUDO_ACCESS: "true"
    ports:
      - "127.0.0.1:12222:2222"
    networks:
      - dmz
      - office
  office-db:
    image: mysql:5.7
    container_name: anqiong-office-db
    environment:
      MYSQL_ROOT_PASSWORD: root
      MYSQL_DATABASE: intranet
    ports:
      - "127.0.0.1:13306:3306"
    volumes:
      - ./mysql-init.sql:/docker-entrypoint-initdb.d/init.sql:ro
    networks:
      - office
  file-server:
    image: dperson/samba
    container_name: anqiong-file-server
    command: '-u "admin;admin123" -s "share;/share;yes;no;no;admin"'
    ports:
      - "127.0.0.1:1445:445"
    volumes:
      - ./share:/share
    networks:
      - office
      - core
networks:
  dmz:
    name: anqiong-dmz
  office:
    name: anqiong-office
  core:
    name: anqiong-core
`
	mysqlInit := `CREATE DATABASE IF NOT EXISTS intranet;
USE intranet;
CREATE TABLE IF NOT EXISTS users (id INT PRIMARY KEY, username VARCHAR(64), password VARCHAR(64));
INSERT INTO users VALUES (1,'admin','P@ssw0rd!') ON DUPLICATE KEY UPDATE password=VALUES(password);
CREATE TABLE IF NOT EXISTS secrets (id INT PRIMARY KEY, flag VARCHAR(255));
INSERT INTO secrets VALUES (1,'flag{anqiong_docker_range_db_13306}') ON DUPLICATE KEY UPDATE flag=VALUES(flag);
`
	return []scenario{
		{
			LabScenario: model.LabScenario{
				ID: "web-basic", Name: "Web 基础靶场", Level: "basic",
				Description: "DVWA + OWASP Juice Shop，两个经典 Web 漏洞靶标，用于验证扫描、指纹与弱口令检测链路。",
				Networks:    []string{"anqiong-web-basic"},
				Services: []model.LabService{
					{Name: "DVWA", Role: "Web 漏洞靶标", Image: "vulnerables/web-dvwa", Ports: []string{"18080"}, Targets: []string{"http://127.0.0.1:18080"}},
					{Name: "Juice Shop", Role: "现代 Web 靶标", Image: "bkimminich/juice-shop", Ports: []string{"13000"}, Targets: []string{"http://127.0.0.1:13000"}},
				},
				Compose: webBasicCompose,
			},
			files: map[string]string{},
		},
		{
			LabScenario: model.LabScenario{
				ID: "dc-chain", Name: "DC 竞赛链靶场", Level: "advanced",
				Description: "DMZ → 运维区 → 核心区三层网络：DVWA 入口、SSH 跳板弱口令、MySQL 弱口令与数据、SMB 文件服务器，模拟渗透赛攻击链。",
				Networks:    []string{"anqiong-dmz", "anqiong-office", "anqiong-core"},
				Services: []model.LabService{
					{Name: "DMZ Web", Role: "公网入口 (DVWA)", Image: "vulnerables/web-dvwa", Ports: []string{"18081"}, Targets: []string{"http://127.0.0.1:18081"}},
					{Name: "Jump Host", Role: "SSH 跳板 admin/admin123", Image: "linuxserver/openssh-server", Ports: []string{"12222"}, Targets: []string{"127.0.0.1:12222"}},
					{Name: "Office DB", Role: "MySQL root/root", Image: "mysql:5.7", Ports: []string{"13306"}, Targets: []string{"127.0.0.1:13306"}},
					{Name: "File Server", Role: "SMB admin/admin123", Image: "dperson/samba", Ports: []string{"1445"}, Targets: []string{"127.0.0.1:1445"}},
				},
				Compose: dcChainCompose,
			},
			files: map[string]string{
				"mysql-init.sql": mysqlInit,
				"share/flag.txt": "flag{anqiong_docker_range_smb_1445}\n",
			},
		},
		{
			LabScenario: model.LabScenario{
				ID: "dc-vmware", Name: "DC-1..DC-9 VM 靶场", Level: "vm",
				Description: "使用本机 H:\\虚拟机\\DC靶机 下的 DC 系列 OVA/VMDK，在 VMware 仅主机网络组网。适用于真实域环境与多层内网渗透训练。属于外部靶场，启动方式见 scripts/import-dc-range.ps1。",
				Networks:    []string{"VMnet1 (host-only)"},
				Services: []model.LabService{
					{Name: "DC-1..DC-9", Role: "VulnHub DC 系列虚拟机", Image: "VMware OVA/VMDK", Ports: []string{}, Targets: []string{"http://<vm-ip>"}},
				},
				Status: "external",
			},
			files: map[string]string{},
		},
	}
}

func (m *Manager) DockerInfo() (bool, string, string) {
	path, err := exec.LookPath("docker")
	if err != nil {
		candidates := []string{
			`C:\Program Files\Docker\Docker\resources\bin\docker.exe`,
			"/usr/bin/docker",
			"/usr/local/bin/docker",
		}
		for _, candidate := range candidates {
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				path = candidate
				err = nil
				break
			}
		}
	}
	if err != nil {
		return false, "", "未检测到 Docker，请先安装 Docker Desktop / Docker Engine"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version", "--format", "{{.Server.Version}}").CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			detail = "请启动 Docker Desktop，或重启 Windows 使 WSL2 生效；Linux 执行 systemctl start docker"
		}
		return false, "", "Docker 已安装，但守护进程未就绪: " + detail
	}
	return true, strings.TrimSpace(string(out)), ""
}

func (m *Manager) Start(id string) (string, error) {
	sc, err := m.st.GetLabScenario(id)
	if err != nil {
		return "", err
	}
	if id == "dc-vmware" {
		return "", fmt.Errorf("VM 靶场需使用 scripts/import-dc-range.ps1 在 VMware 中启动")
	}
	ok, _, msg := m.DockerInfo()
	if !ok {
		return "", fmt.Errorf("%s", msg)
	}
	composePath := filepath.Join(sc.WorkDir, "compose.yaml")
	if _, err := os.Stat(composePath); err != nil {
		return "", fmt.Errorf("靶场编排文件不存在")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", composePath, "up", "-d", "--remove-orphans")
	cmd.Dir = sc.WorkDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("启动失败: %v", err)
	}
	_ = m.st.SetLabStatus(id, "running")
	return string(out), nil
}

func (m *Manager) Stop(id string) (string, error) {
	sc, err := m.st.GetLabScenario(id)
	if err != nil {
		return "", err
	}
	if id == "dc-vmware" {
		return "", fmt.Errorf("VM 靶场请使用 VMware 关闭虚拟机")
	}
	ok, _, msg := m.DockerInfo()
	if !ok {
		return "", fmt.Errorf("%s", msg)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", filepath.Join(sc.WorkDir, "compose.yaml"), "down", "-v", "--remove-orphans")
	cmd.Dir = sc.WorkDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("停止失败: %v", err)
	}
	_ = m.st.SetLabStatus(id, "stopped")
	return string(out), nil
}
