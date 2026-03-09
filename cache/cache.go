package cache

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type CacheEntry struct {
	Content []byte
	Headers http.Header
	Expires time.Time
}

type Cache struct {
	mu       sync.RWMutex
	entries  map[string]*CacheEntry
	cacheDir string
	ttl      time.Duration
}

type CacheMeta struct {
	Headers map[string][]string
	Expires time.Time
}

func NewCache(cacheDir string, ttl time.Duration) (*Cache, error) {
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create cache directory: %w", err)
	}

	c := &Cache{
		entries:  make(map[string]*CacheEntry),
		cacheDir: cacheDir,
		ttl:      ttl,
	}

	c.LoadFromDisk()

	return c, nil
}

func (c *Cache) urlToPath(requestURL string) (dirPath string, queryHash string) {
	parsed, err := url.Parse(requestURL)
	if err != nil {
		hashBytes := sha256.Sum256([]byte(requestURL))
		return filepath.Join(c.cacheDir, "_hash", hex.EncodeToString(hashBytes[:8])), ""
	}

	path := parsed.Path
	path = strings.TrimPrefix(path, "/")
	path = strings.TrimSuffix(path, "/")

	if path == "" {
		path = "_root"
	}

	dirPath = filepath.Join(c.cacheDir, path)

	if parsed.RawQuery != "" {
		queryHashBytes := sha256.Sum256([]byte(parsed.RawQuery))
		queryHash = "_" + hex.EncodeToString(queryHashBytes[:8])
	}

	return dirPath, queryHash
}

func (c *Cache) Get(requestURL string) (*CacheEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	dirPath, queryHash := c.urlToPath(requestURL)
	cacheKey := dirPath + queryHash

	entry, exists := c.entries[cacheKey]
	if !exists {
		return nil, false
	}

	if time.Now().After(entry.Expires) {
		return nil, false
	}

	return entry, true
}

func (c *Cache) Set(requestURL string, content []byte, headers http.Header) {
	c.mu.Lock()
	defer c.mu.Unlock()

	dirPath, queryHash := c.urlToPath(requestURL)
	cacheKey := dirPath + queryHash

	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return
	}

	entry := &CacheEntry{
		Content: content,
		Headers: headers,
		Expires: time.Now().Add(c.ttl),
	}

	c.entries[cacheKey] = entry

	go c.saveToDisk(dirPath, queryHash, entry)
}

func compressData(data []byte) ([]byte, error) {
	var buf strings.Builder
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(data); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}

func decompressData(data []byte) ([]byte, error) {
	gz, err := gzip.NewReader(strings.NewReader(string(data)))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	return io.ReadAll(gz)
}

func (c *Cache) saveToDisk(dirPath, queryHash string, entry *CacheEntry) {
	bodyFile := filepath.Join(dirPath, "body"+queryHash+".gz")
	metaFile := filepath.Join(dirPath, "meta"+queryHash+".json")

	compressed, err := compressData(entry.Content)
	if err != nil {
		return
	}

	if err := os.WriteFile(bodyFile, compressed, 0644); err != nil {
		return
	}

	meta := CacheMeta{
		Headers: entry.Headers,
		Expires: entry.Expires,
	}

	metaData, err := json.Marshal(meta)
	if err != nil {
		os.Remove(bodyFile)
		return
	}

	if err := os.WriteFile(metaFile, metaData, 0644); err != nil {
		os.Remove(bodyFile)
		return
	}
}

func (c *Cache) LoadFromDisk() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.loadFromDir(c.cacheDir)
}

func (c *Cache) loadFromDir(dir string) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for _, file := range files {
		fullPath := filepath.Join(dir, file.Name())

		if file.IsDir() {
			c.loadFromDir(fullPath)
			continue
		}

		if !strings.HasPrefix(file.Name(), "meta") || !strings.HasSuffix(file.Name(), ".json") {
			continue
		}

		metaFile := fullPath
		bodyFile := strings.TrimSuffix(metaFile, ".json")
		bodyFile = strings.Replace(bodyFile, "meta", "body", 1) + ".gz"

		metaData, err := os.ReadFile(metaFile)
		if err != nil {
			continue
		}

		var meta CacheMeta
		if err := json.Unmarshal(metaData, &meta); err != nil {
			continue
		}

		if time.Now().After(meta.Expires) {
			os.Remove(metaFile)
			os.Remove(bodyFile)
			continue
		}

		compressed, err := os.ReadFile(bodyFile)
		if err != nil {
			os.Remove(metaFile)
			continue
		}

		content, err := decompressData(compressed)
		if err != nil {
			os.Remove(metaFile)
			os.Remove(bodyFile)
			continue
		}

		relPath, _ := filepath.Rel(c.cacheDir, dir)
		queryHash := ""
		if strings.Contains(file.Name(), "_") {
			idx := strings.Index(file.Name(), "_")
			queryHash = file.Name()[idx : len(file.Name())-5]
		}

		cacheKey := filepath.Join(c.cacheDir, relPath) + queryHash

		entry := &CacheEntry{
			Content: content,
			Headers: http.Header(meta.Headers),
			Expires: meta.Expires,
		}
		c.entries[cacheKey] = entry
	}
}

func (c *Cache) CleanExpired() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.cleanDir(c.cacheDir)
}

func (c *Cache) cleanDir(dir string) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for _, file := range files {
		fullPath := filepath.Join(dir, file.Name())

		if file.IsDir() {
			c.cleanDir(fullPath)
			continue
		}

		if !strings.HasPrefix(file.Name(), "meta") || !strings.HasSuffix(file.Name(), ".json") {
			continue
		}

		metaData, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}

		var meta CacheMeta
		if err := json.Unmarshal(metaData, &meta); err != nil {
			continue
		}

		if time.Now().After(meta.Expires) {
			cacheKey := dir
			if strings.Contains(file.Name(), "_") {
				idx := strings.Index(file.Name(), "_")
				queryHash := file.Name()[idx : len(file.Name())-5]
				cacheKey += queryHash
			}
			delete(c.entries, cacheKey)

			bodyFile := strings.TrimSuffix(fullPath, ".json")
			bodyFile = strings.Replace(bodyFile, "meta", "body", 1) + ".gz"
			os.Remove(fullPath)
			os.Remove(bodyFile)
		}
	}
}

func (c *Cache) Delete(requestURL string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	dirPath, queryHash := c.urlToPath(requestURL)
	cacheKey := dirPath + queryHash

	delete(c.entries, cacheKey)

	bodyFile := filepath.Join(dirPath, "body"+queryHash+".gz")
	metaFile := filepath.Join(dirPath, "meta"+queryHash+".json")
	os.Remove(bodyFile)
	os.Remove(metaFile)
}
