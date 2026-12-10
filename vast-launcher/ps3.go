package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type r2Config struct {
	Endpoint        string `json:"endpoint"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	Bucket          string `json:"bucket"`
	GameKey         string `json:"game_key"`
}

func launcherDir() string { p, _ := os.Executable(); return filepath.Dir(p) }
func loadR2() ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(launcherDir(), "r2.json"))
	if err != nil {
		return nil, fmt.Errorf("Configure r2.json no PC antes de iniciar")
	}
	var c r2Config
	if json.Unmarshal(b, &c) != nil || c.Endpoint == "" || c.AccessKeyID == "" || c.SecretAccessKey == "" || c.Bucket == "" || !strings.HasPrefix(c.GameKey, "ps3/games/") {
		return nil, fmt.Errorf("Configuração R2 incompleta")
	}
	return json.Marshal(c)
}

// OpenSSH reads RSA PEM directly. Private material never enters command arguments.
func sshIdentity() (string, string, error) {
	if _, err := exec.LookPath("ssh"); err != nil {
		return "", "", fmt.Errorf("OpenSSH Client não instalado")
	}
	privateDir := filepath.Join(launcherDir(), "private")
	if err := os.MkdirAll(privateDir, 0700); err != nil {
		return "", "", err
	}
	path := filepath.Join(privateDir, "ps3_ssh_key")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		key, e := rsa.GenerateKey(rand.Reader, 3072)
		if e != nil {
			return "", "", e
		}
		b = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
		if e = os.WriteFile(path, b, 0600); e != nil {
			return "", "", e
		}
	} else if err != nil {
		return "", "", err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return "", "", fmt.Errorf("Invalid SSH identity")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return "", "", fmt.Errorf("Invalid SSH identity")
	}
	var pub bytes.Buffer
	field := func(b []byte) { _ = binary.Write(&pub, binary.BigEndian, uint32(len(b))); pub.Write(b) }
	mpint := func(n *big.Int) {
		b := n.Bytes()
		if len(b) > 0 && b[0]&128 != 0 {
			b = append([]byte{0}, b...)
		}
		field(b)
	}
	field([]byte("ssh-rsa"))
	mpint(big.NewInt(int64(key.E)))
	mpint(key.N)
	return path, "ssh-rsa " + base64.StdEncoding.EncodeToString(pub.Bytes()), nil
}
func (c *VastClient) attachSSH(i Instance) error {
	_, pub, err := sshIdentity()
	if err != nil {
		return err
	}
	data, code, err := c.do("POST", fmt.Sprintf("/instances/%d/ssh/", i.ID), map[string]string{"ssh_key": pub})
	if err != nil {
		return err
	}
	var result struct {
		Success bool `json:"success"`
	}
	if code >= 300 || json.Unmarshal(data, &result) != nil || !result.Success {
		return fmt.Errorf("SSH key attachment failed")
	}
	return nil
}
func remotePS3(i Instance, action string, input []byte, output io.Writer) error {
	if i.SSHHost == "" || i.SSHPort <= 0 || strings.HasPrefix(i.SSHHost, "-") || strings.ContainsAny(i.SSHHost, " \r\n\t@") {
		return fmt.Errorf("SSH indisponível")
	}
	key, _, err := sshIdentity()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", "-T", "-i", key, "-p", strconv.Itoa(i.SSHPort),
		"-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=2",
		"-o", "StrictHostKeyChecking=accept-new", "-o", "UserKnownHostsFile="+filepath.Join(launcherDir(), fmt.Sprintf("ps3-known-hosts-%d", i.ID)),
		"root@"+i.SSHHost, "/usr/local/bin/ps3-control "+action)
	hideCommand(cmd)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout = output
	cmd.Stderr = io.Discard
	if cmd.Run() != nil {
		return fmt.Errorf("Operação SSH não concluída")
	}
	return nil
}
func isPS3(i Instance) bool { return strings.HasPrefix(i.Label, "game-jota-ps3-until-") }
func (a *app) preparePS3(i Instance) error {
	if !isPS3(i) {
		return nil
	}
	if a.prepared == nil {
		a.prepared = map[int]bool{}
	}
	if !a.prepared[i.ID] {
		b, err := loadR2()
		if err != nil {
			return err
		}
		if err = a.client.attachSSH(i); err != nil {
			return err
		}
		if err = remotePS3(i, "configure", b, io.Discard); err != nil {
			return err
		}
		a.prepared[i.ID] = true
	}
	var out bytes.Buffer
	if err := remotePS3(i, "status", nil, &out); err != nil {
		return err
	}
	if strings.TrimSpace(out.String()) != "ready" {
		return fmt.Errorf("Baixando jogo e restaurando saves do R2…")
	}
	return nil
}

// Always keep an independent local backup before attempting remote upload.
func backupPS3(i Instance) error {
	dir := filepath.Join(launcherDir(), "save-backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".saves-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	err = remotePS3(i, "backup", nil, f)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(dir, fmt.Sprintf("ps3-%d-%d.tar.gz", i.ID, time.Now().UnixNano())))
}
func (a *app) preservePS3(i Instance) (string, error) {
	if !isPS3(i) {
		return "", nil
	}
	// A stopped container must be resumed before SSH and save synchronization.
	if i.ActualStatus != "running" {
		if err := a.client.SetInstanceState(i.ID, "running"); err != nil {
			return "", err
		}
		return "", fmt.Errorf("Religando GPU para salvar…")
	}
	_ = a.client.attachSSH(i)
	localErr := backupPS3(i)
	remoteErr := remotePS3(i, "save", nil, io.Discard)
	if remoteErr == nil {
		return "", nil
	}
	if localErr == nil {
		return " • R2 indisponível; saves preservados em save-backups no PC", nil
	}
	return "", fmt.Errorf("Não foi possível preservar os saves; GPU mantida para nova tentativa")
}
