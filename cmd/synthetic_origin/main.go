package main

import (
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"httpoversip/appsupport"
)

type splitmix64 struct{ state uint64 }

func (x *splitmix64) next() uint64 {
	x.state += 0x9e3779b97f4a7c15
	z := x.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}
func fillDeterministic(dst []byte, seed uint64, startOffset int64) {
	if len(dst) == 0 {
		return
	}
	g := &splitmix64{state: seed + uint64(startOffset/8)}
	base := int(startOffset % 8)
	for i := 0; i < len(dst); {
		value := g.next()
		for j := base; j < 8 && i < len(dst); j++ {
			dst[i] = byte(value >> (8 * j))
			i++
		}
		base = 0
	}
}

type byteRange struct{ start, end int64 }

func (r byteRange) len() int64 {
	if r.end < r.start {
		return 0
	}
	return r.end - r.start + 1
}

func main() {
	listen := flag.String("listen", ":18081", "监听地址")
	defaultBytes := flag.Int64("default-bytes", 256*1024*1024, "默认返回字节数")
	defaultRateBPS := flag.Int64("default-rate-bps", 0, "默认限速")
	defaultChunkBytes := flag.Int("default-chunk-bytes", 64*1024, "默认发送块大小")
	seed := flag.Uint64("seed", 1, "默认随机种子")
	jsonLogs := flag.Bool("json-logs", true, "是否输出 JSON 日志")
	logFile := flag.String("log-file", "", "日志文件")
	flag.Parse()
	resolvedLogFile := strings.TrimSpace(*logFile)
	if resolvedLogFile == "" {
		resolvedLogFile = appsupport.DefaultLogFile("synthetic_origin", "")
	}
	writer, closer, err := appsupport.OpenTeeLogFile(resolvedLogFile, os.Stdout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open log file: %v\n", err)
		os.Exit(1)
	}
	defer closer.Close()
	var logger *slog.Logger
	if *jsonLogs {
		logger = slog.New(slog.NewJSONHandler(writer, &slog.HandlerOptions{Level: slog.LevelInfo}))
	} else {
		logger = slog.New(slog.NewTextHandler(writer, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/download/random", func(w http.ResponseWriter, r *http.Request) {
		serveDeterministicObject(w, r, logger, *defaultBytes, *defaultRateBPS, *defaultChunkBytes, *seed)
	})
	server := &http.Server{Addr: *listen, Handler: mux}
	logger.Info("synthetic origin starting", "listen", *listen, "log_file", resolvedLogFile)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("synthetic origin stopped", "error", err)
		os.Exit(1)
	}
}

func serveDeterministicObject(w http.ResponseWriter, r *http.Request, logger *slog.Logger, defaultBytes int64, defaultRateBPS int64, defaultChunkBytes int, seed uint64) {
	start := time.Now()
	bytesTotal := firstPositiveInt64(queryInt64(r, "bytes"), defaultBytes)
	rateBPS := firstPositiveInt64(queryInt64(r, "rate_bps"), defaultRateBPS)
	chunkBytes := firstPositiveInt(queryInt(r, "chunk_bytes"), defaultChunkBytes)
	transferID := firstNonEmpty(r.Header.Get("X-SIPTunnel-Download-Transfer-ID"), fmt.Sprintf("synthetic-%d", start.UnixNano()))
	rangeValue := strings.TrimSpace(r.Header.Get("Range"))
	etag := fmt.Sprintf("\"synthetic-%d-%d\"", seed, bytesTotal)
	lastModified := start.UTC().Add(-time.Hour).Format(http.TimeFormat)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("ETag", etag)
	w.Header().Set("Last-Modified", lastModified)
	w.Header().Set("X-SIPTunnel-Download-Transfer-ID", transferID)
	rng, partial, err := parseSingleRange(rangeValue, bytesTotal)
	if err != nil {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", bytesTotal))
		http.Error(w, err.Error(), http.StatusRequestedRangeNotSatisfiable)
		logger.Warn("synthetic invalid range", "range", rangeValue, "bytes_total", bytesTotal, "error", err)
		return
	}
	if !partial {
		rng = byteRange{start: 0, end: bytesTotal - 1}
	}
	contentLength := rng.len()
	if partial {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", rng.start, rng.end, bytesTotal))
		w.Header().Set("Content-Length", strconv.FormatInt(contentLength, 10))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.Header().Set("Content-Length", strconv.FormatInt(contentLength, 10))
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	if r.Method == http.MethodHead {
		return
	}
	buf := make([]byte, chunkBytes)
	var sent int64
	for sent < contentLength {
		remaining := contentLength - sent
		toWrite := chunkBytes
		if int64(toWrite) > remaining {
			toWrite = int(remaining)
		}
		fillDeterministic(buf[:toWrite], seed, rng.start+sent)
		n, err := w.Write(buf[:toWrite])
		sent += int64(n)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if err != nil {
			logger.Warn("synthetic download aborted", "range", rangeValue, "error", err)
			return
		}
		if rateBPS > 0 {
			targetElapsed := time.Duration(float64(sent*8) / float64(rateBPS) * float64(time.Second))
			if sleepFor := targetElapsed - time.Since(start); sleepFor > 0 {
				time.Sleep(sleepFor)
			}
		}
	}
}

func parseSingleRange(value string, total int64) (byteRange, bool, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return byteRange{}, false, nil
	}
	if !strings.HasPrefix(strings.ToLower(value), "bytes=") {
		return byteRange{}, false, fmt.Errorf("unsupported range %q", value)
	}
	parts := strings.Split(strings.TrimSpace(value[len("bytes="):]), ",")
	if len(parts) != 1 {
		return byteRange{}, false, fmt.Errorf("multi-range is not supported")
	}
	part := strings.TrimSpace(parts[0])
	i := strings.IndexByte(part, '-')
	if i < 0 {
		return byteRange{}, false, fmt.Errorf("invalid range %q", value)
	}
	left, right := strings.TrimSpace(part[:i]), strings.TrimSpace(part[i+1:])
	if left == "" {
		suffix, err := strconv.ParseInt(right, 10, 64)
		if err != nil || suffix <= 0 || suffix > total {
			return byteRange{}, false, fmt.Errorf("invalid suffix range %q", value)
		}
		return byteRange{start: total - suffix, end: total - 1}, true, nil
	}
	start, err := strconv.ParseInt(left, 10, 64)
	if err != nil || start < 0 || start >= total {
		return byteRange{}, false, fmt.Errorf("invalid range start %q", value)
	}
	if right == "" {
		return byteRange{start: start, end: total - 1}, true, nil
	}
	end, err := strconv.ParseInt(right, 10, 64)
	if err != nil || end < start {
		return byteRange{}, false, fmt.Errorf("invalid range end %q", value)
	}
	if end >= total {
		end = total - 1
	}
	return byteRange{start: start, end: end}, true, nil
}
func queryInt64(r *http.Request, key string) int64 {
	if r == nil {
		return 0
	}
	value := strings.TrimSpace(r.URL.Query().Get(key))
	if value == "" {
		return 0
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0
	}
	return parsed
}
func queryInt(r *http.Request, key string) int { return int(queryInt64(r, key)) }
func firstPositiveInt64(values ...int64) int64 {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}
func firstPositiveInt(values ...int) int {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
