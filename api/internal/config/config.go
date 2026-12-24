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
	"strconv"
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
	}

	env := &strictEnv{}
	cfg.Node = NodeConfig{
		MaxPerInstance:       env.int("NODE_MAX_PER_INSTANCE", 50),
		AllowLoopback:        env.bool("NODE_ALLOW_LOOPBACK", false),
		TestTimeoutSec:       env.int("NODE_TEST_TIMEOUT_SEC", 10),
		DisabledReminderDays: env.int("NODE_DISABLED_REMINDER_DAYS", 7),
		PollInterval:         getEnv("NODE_POLL_INTERVAL", "30s"),
		SyncInterval:         getEnv("NODE_SYNC_INTERVAL", "60s"),
		SchemaInterval:       getEnv("NODE_SCHEMA_INTERVAL", "5m"),
		PollTimeout:          getEnv("NODE_POLL_TIMEOUT", "3s"),
		PollConcurrency:      env.int("NODE_POLL_CONCURRENCY", 10),
		MaxBodyBytes:         env.int64("NODE_MAX_BODY_BYTES", 64<<20),
		DriftConfirmations:   env.int("NODE_DRIFT_CONFIRMATIONS", 2),
		BlockCGNAT:           env.bool("NODE_BLOCK_CGNAT", false),
	}
	if env.err != nil {
		return nil, fmt.Errorf("invalid node configuration: %w", env.err)
	}

	blocked, err := parseCIDRList("NODE_BLOCKED_CIDRS")
	if err != nil {
		return nil, fmt.Errorf("invalid node configuration: %w", err)
	}
	cfg.Node.BlockedCIDRs = blocked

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

// The NODE_* settings are read strictly: unset gives the default, and a value
// that does not read whole stops the start with the variable's name. Read
// leniently, NODE_MAX_PER_INSTANCE=1O0 (a letter O) gave a limit of 1 and
// NODE_ALLOW_LOOPBACK=on gave false, each without a word.

// parseStrictBoolEnv reads true/1/yes or false/0/no, in any case.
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

// parseStrictIntEnv reads a whole number in base 10, nothing before or after
// it but spaces.
func parseStrictIntEnv(key string, defaultValue int64) (int64, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return defaultValue, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %q is not a whole number", key, os.Getenv(key))
	}
	return n, nil
}

// strictEnv reads several settings and keeps the first error, so a list of
// reads stays a list.
type strictEnv struct{ err error }

func (e *strictEnv) keep(err error) {
	if e.err == nil {
		e.err = err
	}
}

func (e *strictEnv) int(key string, defaultValue int) int {
	n, err := parseStrictIntEnv(key, int64(defaultValue))
	if err != nil {
		e.keep(err)
		return defaultValue
	}
	if n != int64(int(n)) {
		e.keep(fmt.Errorf("%s: %d is out of range", key, n))
		return defaultValue
	}
	return int(n)
}

func (e *strictEnv) int64(key string, defaultValue int64) int64 {
	n, err := parseStrictIntEnv(key, defaultValue)
	if err != nil {
		e.keep(err)
		return defaultValue
	}
	return n
}

func (e *strictEnv) bool(key string, defaultValue bool) bool {
	b, err := parseStrictBoolEnv(key, defaultValue)
	if err != nil {
		e.keep(err)
		return defaultValue
	}
	return b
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
		d, err := time.ParseDuration(value)
		if err != nil {
			return fmt.Errorf("invalid %s: %w", key, err)
		}
		// 0s would be no timeout at all, and an interval the poller replaced
		// with its default without a word.
		if d <= 0 {
			return fmt.Errorf("%s must be positive, got %s", key, value)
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
