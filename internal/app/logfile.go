package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Batas log teknis: 5 MB per file, simpan 5 file (posmekar.log, .1 ... .4).
const (
	LogMaxSize  = 5 << 20
	LogMaxFiles = 5
)

// RotatingLog adalah io.Writer untuk data\posmekar.log dengan rotasi ukuran.
type RotatingLog struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

// OpenLog membuka (atau membuat) file log di folder dir.
func OpenLog(dir string) (*RotatingLog, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	l := &RotatingLog{path: filepath.Join(dir, "posmekar.log")}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *RotatingLog) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	st, _ := f.Stat()
	l.f = f
	l.size = 0
	if st != nil {
		l.size = st.Size()
	}
	return nil
}

func (l *RotatingLog) rotate() {
	_ = l.f.Close()
	_ = os.Remove(fmt.Sprintf("%s.%d", l.path, LogMaxFiles-1))
	for i := LogMaxFiles - 2; i >= 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", l.path, i), fmt.Sprintf("%s.%d", l.path, i+1))
	}
	_ = os.Rename(l.path, l.path+".1")
	_ = l.open()
}

func (l *RotatingLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return len(p), nil
	}
	if l.size+int64(len(p)) > LogMaxSize {
		l.rotate()
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}
