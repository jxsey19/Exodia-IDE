package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type GitHubConfig struct {
	Token     string `json:"-"`
	Owner     string `json:"owner"`
	Repo      string `json:"repo"`
	Branch    string `json:"branch"`
	LocalPath string `json:"local_path"`
}

type GitHubUser struct {
	Login string `json:"login"`
	Name  string `json:"name"`
}

type GitHubClient struct {
	CFG        GitHubConfig
	HTTPClient *http.Client
}

func NewGitHubClient(cfg GitHubConfig) *GitHubClient {
	if strings.TrimSpace(cfg.Token) == "" {
		cfg.Token = strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
	}
	if cfg.Branch == "" {
		cfg.Branch = "main"
	}
	return &GitHubClient{
		CFG: cfg,
		HTTPClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

func (c *GitHubClient) CheckAuth(ctx context.Context) (*GitHubUser, error) {
	if strings.TrimSpace(c.CFG.Token) == "" {
		return nil, errors.New("token GitHub manquant (GITHUB_TOKEN ou champ Token)")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/user", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.CFG.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "exodia-ide")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth GitHub échouée (HTTP %d)", resp.StatusCode)
	}

	var user GitHubUser
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		return nil, err
	}
	return &user, nil
}

func (c *GitHubClient) remoteURL() (string, error) {
	if c.CFG.Owner == "" || c.CFG.Repo == "" {
		return "", errors.New("owner et repo GitHub requis")
	}
	return fmt.Sprintf("https://github.com/%s/%s.git", c.CFG.Owner, c.CFG.Repo), nil
}

func (c *GitHubClient) runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func (c *GitHubClient) Clone(ctx context.Context, parentDir string) (string, error) {
	remote, err := c.remoteURL()
	if err != nil {
		return "", err
	}
	dest := filepath.Join(parentDir, c.CFG.Repo)
	if c.CFG.Token != "" {
		authed := fmt.Sprintf("https://x-access-token:%s@github.com/%s/%s.git", c.CFG.Token, c.CFG.Owner, c.CFG.Repo)
		_, err = c.runGit(ctx, parentDir, "clone", "--branch", c.CFG.Branch, authed, dest)
		return dest, err
	}
	_, err = c.runGit(ctx, parentDir, "clone", "--branch", c.CFG.Branch, remote, dest)
	return dest, err
}

func (c *GitHubClient) Pull(ctx context.Context) (string, error) {
	return c.runGit(ctx, c.CFG.LocalPath, "pull", "--ff-only", "origin", c.CFG.Branch)
}

func (c *GitHubClient) Push(ctx context.Context, commitMsg string) (string, error) {
	if _, err := c.runGit(ctx, c.CFG.LocalPath, "add", "-A"); err != nil {
		return "", err
	}
	if strings.TrimSpace(commitMsg) == "" {
		commitMsg = "update from exodia"
	}
	if _, err := c.runGit(ctx, c.CFG.LocalPath, "commit", "-m", commitMsg); err != nil {
		return "", err
	}
	if c.CFG.Token != "" {
		authed := fmt.Sprintf("https://x-access-token:%s@github.com/%s/%s.git", c.CFG.Token, c.CFG.Owner, c.CFG.Repo)
		return c.runGit(ctx, c.CFG.LocalPath, "push", authed, "HEAD:"+c.CFG.Branch)
	}
	return c.runGit(ctx, c.CFG.LocalPath, "push", "origin", c.CFG.Branch)
}
