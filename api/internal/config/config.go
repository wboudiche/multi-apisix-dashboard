// Licensed to the Apache Software Foundation (ASF) under one or more
// contributor license agreements.  See the NOTICE file distributed with
// this work for additional information regarding copyright ownership.
// The ASF licenses this file to You under the Apache License, Version 2.0
// (the "License"); you may not use this file except in compliance with
// the License.  You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package config

import (
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

type Config struct {
	Server   ServerConfig
	Etcd     EtcdConfig
	JWT      JWTConfig
	Security SecurityConfig
	Node     NodeConfig
}

type ServerConfig struct {
	Port string
	Host string
	// UIDir is the directory holding the built frontend (vite dist/). Empty
	// disables static serving, which is the dev and test default.
	UIDir string
}

type EtcdConfig struct {
	Endpoints []string
	Username  string
	Password  string
	Prefix    string // /apisix-dashboard prefix
}

type JWTConfig struct {
	Secret        string
	AccessExpiry  time.Duration
	RefreshExpiry time.Duration
}

type SecurityConfig struct {
	AdminPassword string
	BcryptCost    int
}

type NodeConfig struct {
	MaxPerInstance       int
	AllowLoopback        bool
	TestTimeoutSec       int
	DisabledReminderDays int
	PollInterval         string
	SyncInterval         string
	SchemaInterval       string
	PollTimeout          string
	PollConcurrency      int
	MaxBodyBytes         int64
	DriftConfirmations   int
	// BlockCGNAT refuses 100.64.0.0/10 to nodes (NODE_BLOCK_CGNAT, default
	// false: data planes can live there).
	BlockCGNAT bool
	// BlockedCIDRs are the ranges NODE_BLOCKED_CIDRS (comma-separated) adds
	// to the ranges the node guard always refuses.
	BlockedCIDRs []*net.IPNet
}

func Load() (*Config, error) {
	cfg := &Config{
		Server: ServerConfig{
			Port:  getEnv("PORT", "8080"),
			Host:  getEnv("HOST", "0.0.0.0"),
			UIDir: os.Getenv("UI_DIR"),
		},
		Etcd: EtcdConfig{
			Endpoints: parseEnvList("ETCD_ENDPOINTS", "http://localhost:2379"),
			Username:  os.Getenv("ETCD_USERNAME"),
			Password:  os.Getenv("ETCD_PASSWORD"),
			Prefix:    "/apisix-dashboard",
		},
		JWT: JWTConfig{
			Secret:        os.Getenv("JWT_SECRET"),
			AccessExpiry:  15 * time.Minute,
			RefreshExpiry: 7 * 24 * time.Hour,
		},
		Security: SecurityConfig{
			AdminPassword: getEnv("ADMIN_PASSWORD", "admin"),
			BcryptCost:    10,
		},
		Node: NodeConfig{
			MaxPerInstance:       parseIntEnv("NODE_MAX_PER_INSTANCE", 50),
			AllowLoopback:        parseBoolEnv("NODE_ALLOW_LOOPBACK", false),
			TestTimeoutSec:       parseIntEnv("NODE_TEST_TIMEOUT_SEC", 10),
			DisabledReminderDays: parseIntEnv("NODE_DISABLED_REMINDER_DAYS", 7),
			PollInterval:         getEnv("NODE_POLL_INTERVAL", "30s"),
			SyncInterval:         getEnv("NODE_SYNC_INTERVAL", "60s"),
			SchemaInterval:       getEnv("NODE_SCHEMA_INTERVAL", "5m"),
			PollTimeout:          getEnv("NODE_POLL_TIMEOUT", "3s"),
			PollConcurrency:      parseIntEnv("NODE_POLL_CONCURRENCY", 10),
			MaxBodyBytes:         parseInt64Env("NODE_MAX_BODY_BYTES", 8388608),
			DriftConfirmations:   parseIntEnv("NODE_DRIFT_CONFIRMATIONS", 2),
		},
	}

	blocked, err := parseCIDRList("NODE_BLOCKED_CIDRS")
	if err != nil {
		return nil, fmt.Errorf("invalid node configuration: %w", err)
	}
	cfg.Node.BlockedCIDRs = blocked
	blockCGNAT, err := parseStrictBoolEnv("NODE_BLOCK_CGNAT", false)
	if err != nil {
		return nil, fmt.Errorf("invalid node configuration: %w", err)
	}
	cfg.Node.BlockCGNAT = blockCGNAT

	// Validate node configuration
	if err := ValidateNodeConfig(cfg.Node); err != nil {
		return nil, fmt.Errorf("invalid node configuration: %w", err)
	}

	return cfg, nil
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// parseEnvList reads a comma-separated environment variable into a slice,
// trimming whitespace and dropping empty items. A variable that is unset or
// contains nothing but separators yields the single default value.
// parseStrictBoolEnv reads a boolean that guards something: unlike
// parseBoolEnv, a value it cannot read stops the start instead of falling back
// to the default, so NODE_BLOCK_CGNAT=ture does not quietly allow the range.
func parseStrictBoolEnv(key string, defaultValue bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "":
		return defaultValue, nil
	case "true", "1", "yes":
		return true, nil
	case "false", "0", "no":
		return false, nil
	default:
		return false, fmt.Errorf("%s: %q is not a boolean (true or false)", key, os.Getenv(key))
	}
}

// parseCIDRList reads a comma-separated list of CIDRs. A single address with
// no prefix length is that address alone (/32 or /128): it can mean nothing
// else, and the compose files write fd00:ec2::254 that way. An entry that is
// neither stops the start: a range meant to be refused must not be dropped
// silently.
func parseCIDRList(key string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		if ip := net.ParseIP(item); ip != nil {
			bits := 8 * net.IPv6len
			if v4 := ip.To4(); v4 != nil {
				ip, bits = v4, 8*net.IPv4len
			}
			out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, n, err := net.ParseCIDR(item)
		if err != nil {
			return nil, fmt.Errorf("%s: %q is not a CIDR nor an address", key, item)
		}
		out = append(out, n)
	}
	return out, nil
}

func parseEnvList(key, defaultValue string) []string {
	var out []string
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	if len(out) == 0 {
		return []string{defaultValue}
	}
	return out
}

// parseBoolEnv reads a boolean environment variable, returning defaultValue
// if the variable is unset or cannot be parsed.
func parseBoolEnv(key string, defaultValue bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	switch strings.ToLower(value) {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	default:
		return defaultValue
	}
}

// parseIntEnv reads an integer environment variable, returning defaultValue
// if the variable is unset or cannot be parsed.
func parseIntEnv(key string, defaultValue int) int {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	var parsed int
	if _, err := fmt.Sscanf(value, "%d", &parsed); err != nil {
		return defaultValue
	}
	return parsed
}

// parseInt64Env reads an int64 environment variable, returning defaultValue
// if the variable is unset or cannot be parsed.
func parseInt64Env(key string, defaultValue int64) int64 {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	var parsed int64
	if _, err := fmt.Sscanf(value, "%d", &parsed); err != nil {
		return defaultValue
	}
	return parsed
}

// ValidateNodeConfig validates the node configuration, ensuring all durations
// parse correctly and all integers are positive.
func ValidateNodeConfig(cfg NodeConfig) error {
	// Validate duration strings
	durations := map[string]string{
		"NODE_POLL_INTERVAL":   cfg.PollInterval,
		"NODE_SYNC_INTERVAL":   cfg.SyncInterval,
		"NODE_SCHEMA_INTERVAL": cfg.SchemaInterval,
		"NODE_POLL_TIMEOUT":    cfg.PollTimeout,
	}
	for key, value := range durations {
		if _, err := time.ParseDuration(value); err != nil {
			return fmt.Errorf("invalid %s: %w", key, err)
		}
	}

	// Validate positive integers
	if cfg.MaxPerInstance <= 0 {
		return fmt.Errorf("NODE_MAX_PER_INSTANCE must be positive, got %d", cfg.MaxPerInstance)
	}
	if cfg.TestTimeoutSec <= 0 {
		return fmt.Errorf("NODE_TEST_TIMEOUT_SEC must be positive, got %d", cfg.TestTimeoutSec)
	}
	if cfg.PollConcurrency <= 0 {
		return fmt.Errorf("NODE_POLL_CONCURRENCY must be positive, got %d", cfg.PollConcurrency)
	}
	if cfg.MaxBodyBytes <= 0 {
		return fmt.Errorf("NODE_MAX_BODY_BYTES must be positive, got %d", cfg.MaxBodyBytes)
	}
	if cfg.DisabledReminderDays <= 0 {
		return fmt.Errorf("NODE_DISABLED_REMINDER_DAYS must be positive, got %d", cfg.DisabledReminderDays)
	}
	if cfg.DriftConfirmations <= 0 {
		return fmt.Errorf("NODE_DRIFT_CONFIRMATIONS must be positive, got %d", cfg.DriftConfirmations)
	}

	return nil
}

// GetNodePollConcurrency returns the node poll concurrency setting
func (c *Config) GetNodePollConcurrency() int {
	return c.Node.PollConcurrency
}

// GetNodeAllowLoopback returns whether loopback addresses are allowed for nodes
func (c *Config) GetNodeAllowLoopback() bool {
	return c.Node.AllowLoopback
}

// GetNodeBlockCGNAT returns whether the node guard refuses CGNAT addresses.
func (c *Config) GetNodeBlockCGNAT() bool {
	return c.Node.BlockCGNAT
}

// GetNodeBlockedCIDRs returns the ranges NODE_BLOCKED_CIDRS adds to the node
// guard's policy.
func (c *Config) GetNodeBlockedCIDRs() []*net.IPNet {
	return c.Node.BlockedCIDRs
}

// GetNodePollTimeout returns the node poll timeout in seconds
func (c *Config) GetNodePollTimeout() int {
	return c.Node.TestTimeoutSec
}
