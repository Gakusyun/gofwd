package utils

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

const (
	PIDFile = "./fwd.pid"
)

func WritePIDFile(pid int) error {
	return os.WriteFile(PIDFile, []byte(strconv.Itoa(pid)), 0644)
}

func ReadPIDFile() (int, error) {
	data, err := os.ReadFile(PIDFile)
	if err != nil {
		return 0, fmt.Errorf("failed to read PID file: %w", err)
	}

	pid, err := strconv.Atoi(string(data))
	if err != nil {
		return 0, fmt.Errorf("invalid PID in file: %w", err)
	}

	return pid, nil
}

func RemovePIDFile() error {
	return os.Remove(PIDFile)
}

func StopProcess(pid int) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("failed to find process: %w", err)
	}

	if err := process.Signal(syscall.SIGTERM); err != nil {
		return fmt.Errorf("failed to send SIGTERM: %w", err)
	}

	for i := 0; i < 10; i++ {
		time.Sleep(500 * time.Millisecond)
		if err := process.Signal(syscall.Signal(0)); err != nil {
			return nil
		}
	}

	return fmt.Errorf("process did not stop gracefully")
}

func IsProcessRunning(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}

	err = process.Signal(syscall.Signal(0))
	return err == nil
}

type Logger struct {
	*log.Logger
	logFile *os.File
	level   string
}

func NewLogger(logFilePath, level string, daemon bool) (*Logger, error) {
	var writer io.Writer = os.Stdout

	var logFile *os.File
	var err error

	if daemon {
		logFile, err = os.OpenFile(logFilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return nil, fmt.Errorf("failed to open log file: %w", err)
		}
		writer = logFile
	}

	return &Logger{
		Logger:  log.New(writer, "", log.LstdFlags),
		logFile: logFile,
		level:   level,
	}, nil
}

func (l *Logger) Close() error {
	if l.logFile != nil {
		return l.logFile.Close()
	}
	return nil
}

func (l *Logger) shouldLog(level string) bool {
	levels := map[string]int{
		"debug": 0,
		"info":  1,
		"warn":  2,
		"error": 3,
	}

	return levels[level] >= levels[l.level]
}

func (l *Logger) Debug(format string, args ...interface{}) {
	if l.shouldLog("debug") {
		l.Printf("[DEBUG] "+format, args...)
	}
}

func (l *Logger) Info(format string, args ...interface{}) {
	if l.shouldLog("info") {
		l.Printf("[INFO] "+format, args...)
	}
}

func (l *Logger) Warn(format string, args ...interface{}) {
	if l.shouldLog("warn") {
		l.Printf("[WARN] "+format, args...)
	}
}

func (l *Logger) Error(format string, args ...interface{}) {
	if l.shouldLog("error") {
		l.Printf("[ERROR] "+format, args...)
	}
}

func WaitForShutdown(shutdownFunc func()) {
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	<-sigChan
	shutdownFunc()
}

func ParseCleanupTime(timeStr string) (int, int, error) {
	var hour, minute int
	_, err := fmt.Sscanf(timeStr, "%d:%d", &hour, &minute)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid time format: %w", err)
	}
	return hour, minute, nil
}

func CalculateNextCleanupDuration(hour, minute int) time.Duration {
	now := time.Now()
	next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())

	if next.Before(now) {
		next = next.Add(24 * time.Hour)
	}

	return time.Until(next)
}
