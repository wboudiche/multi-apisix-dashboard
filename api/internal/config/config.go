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
	MaxPerInstance      int
	AllowLoopback       bool
	TestTimeoutSec      int
	DisableReminderDays int
}

func Load() *Config {
	return &Config{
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
			MaxPerInstance:      parseIntEnv("NODE_MAX_PER_INSTANCE", 50),
			AllowLoopback:       parseBoolEnv("NODE_ALLOW_LOOPBACK", false),
			TestTimeoutSec:      parseIntEnv("NODE_TEST_TIMEOUT_SEC", 10),
			DisableReminderDays: parseIntEnv("NODE_DISABLE_REMINDER_DAYS", 30),
		},
	}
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
