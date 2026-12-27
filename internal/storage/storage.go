package storage

import (
	"fmt"
	"strings"
)

type Driver interface {
	ID() int
	Name() string
	Write(itemID string, content []byte) error
	Read(itemID string) ([]byte, error)
	Delete(itemID string) error
	Exists(itemID string) (bool, error)
}

const (
	DatabaseStorageID = 1
	ExternalStorageID = 2
)

type Config struct {
	Type              string
	Path              string
	Bucket            string
	Region            string
	AccessKeyID       string
	SecretAccessKeyID string
	Endpoint          string
}

func ParseConnectionString(connectionString string) (*Config, error) {
	if strings.TrimSpace(connectionString) == "" {
		return &Config{Type: "Database"}, nil
	}
	out := &Config{}
	for _, part := range strings.Split(connectionString, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		idx := strings.Index(part, "=")
		if idx < 0 {
			return nil, fmt.Errorf("Invalid storage connection string part: %q", part)
		}
		key := strings.TrimSpace(part[:idx])
		value := strings.TrimSpace(part[idx+1:])
		switch key {
		case "Type":
			switch value {
			case "Database", "Filesystem", "S3":
				out.Type = value
			default:
				return nil, fmt.Errorf("Invalid storage type: %q", value)
			}
		case "Path":
			out.Path = value
		case "Bucket":
			out.Bucket = value
		case "Region":
			out.Region = value
		case "AccessKeyId":
			out.AccessKeyID = value
		case "SecretAccessKeyId":
			out.SecretAccessKeyID = value
		case "Endpoint":
			out.Endpoint = value
		case "Mode":
		default:
			return nil, fmt.Errorf("Invalid storage connection string key: %q", key)
		}
	}
	if out.Type == "" {
		return nil, fmt.Errorf("Storage Type must be specified")
	}
	return out, nil
}

func Load(connectionString string) (Driver, error) {
	cfg, err := ParseConnectionString(connectionString)
	if err != nil {
		return nil, err
	}
	switch cfg.Type {
	case "Database":
		return nil, nil
	case "Filesystem":
		if cfg.Path == "" {
			return nil, fmt.Errorf("Path must be set for Filesystem storage driver")
		}
		return NewFS(cfg.Path)
	case "S3":
		return NewS3(cfg)
	}
	return nil, fmt.Errorf("Invalid storage type: %q", cfg.Type)
}
