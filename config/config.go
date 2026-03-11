package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Server ServerConfig
	Proxy  ProxyConfig
	Cache  CacheConfig
	Log    LogConfig
}

type ServerConfig struct {
	ListenAddr   string
	ReadTimeout  int
	WriteTimeout int
	IdleTimeout  int
}

type ProxyConfig struct {
	TargetURL string
}

type CacheConfig struct {
	CacheDir    string
	CacheTTL    int
	CleanupTime string
}

type LogConfig struct {
	LogFile  string
	LogLevel string
}

func LoadConfig(configPath string) (*Config, error) {
	cfg := &Config{
		Server: ServerConfig{
			ListenAddr:   "0.0.0.0:8080",
			ReadTimeout:  30,
			WriteTimeout: 30,
			IdleTimeout:  60,
		},
		Proxy: ProxyConfig{
			TargetURL: "https://api.github.com",
		},
		Cache: CacheConfig{
			CacheDir:    "./.gofwd/cache",
			CacheTTL:    20,
			CleanupTime: "00:00",
		},
		Log: LogConfig{
			LogFile:  "./.gofwd/log/gofwd.log",
			LogLevel: "info",
		},
	}

	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return cfg, nil
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	var currentSection string
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if len(line) == 0 || line[0] == '#' {
			continue
		}

		if strings.HasSuffix(line, ":") {
			currentSection = strings.TrimSuffix(line, ":")
			continue
		}

		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])

		if idx := strings.Index(value, "#"); idx != -1 {
			value = strings.TrimSpace(value[:idx])
		}
		value = strings.Trim(value, "\"")

		switch currentSection {
		case "server":
			switch key {
			case "listen_addr":
				cfg.Server.ListenAddr = value
			case "read_timeout":
				if v, err := strconv.Atoi(value); err == nil {
					cfg.Server.ReadTimeout = v
				}
			case "write_timeout":
				if v, err := strconv.Atoi(value); err == nil {
					cfg.Server.WriteTimeout = v
				}
			case "idle_timeout":
				if v, err := strconv.Atoi(value); err == nil {
					cfg.Server.IdleTimeout = v
				}
			}
		case "proxy":
			if key == "target_url" {
				cfg.Proxy.TargetURL = value
			}
		case "cache":
			switch key {
			case "cache_dir":
				cfg.Cache.CacheDir = value
			case "cache_ttl":
				if v, err := strconv.Atoi(value); err == nil {
					cfg.Cache.CacheTTL = v
				}
			case "cleanup_time":
				cfg.Cache.CleanupTime = value
			}
		case "log":
			switch key {
			case "log_file":
				cfg.Log.LogFile = value
			case "log_level":
				cfg.Log.LogLevel = value
			}
		}
	}

	return cfg, nil
}

func GenerateConfig(configPath string) error {
	defaultConfig := `# 服务配置
server:
  listen_addr: "0.0.0.0:8080"    # 监听地址
  read_timeout: 30               # 读取超时（秒）
  write_timeout: 30              # 写入超时（秒）
  idle_timeout: 60               # 空闲超时（秒）

# 反向代理配置
proxy:
  target_url: "https://api.github.com"  # 目标代理地址

# 缓存配置
cache:
  cache_dir: "./.gofwd/cache"    # 缓存目录
  cache_ttl: 20                  # 缓存有效期（分钟）
  cleanup_time: "00:00"          # 每日清理时间（HH:MM）

# 日志配置
log:
  log_file: "./.gofwd/log/gofwd.log"  # 日志文件路径
  log_level: "info"              # 日志级别（debug/info/warn/error）
`

	if err := os.WriteFile(configPath, []byte(defaultConfig), 0644); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}

	return nil
}

func (c *Config) GetReadTimeout() time.Duration {
	return time.Duration(c.Server.ReadTimeout) * time.Second
}

func (c *Config) GetWriteTimeout() time.Duration {
	return time.Duration(c.Server.WriteTimeout) * time.Second
}

func (c *Config) GetIdleTimeout() time.Duration {
	return time.Duration(c.Server.IdleTimeout) * time.Second
}

func (c *Config) GetCacheTTL() time.Duration {
	return time.Duration(c.Cache.CacheTTL) * time.Minute
}
