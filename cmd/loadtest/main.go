package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"httpoversip/appsupport"
)

type summary struct {
	Mode              string        `json:"mode"`
	Requests          int           `json:"requests"`
	Concurrency       int           `json:"concurrency"`
	Success           int           `json:"success"`
	Failures          int           `json:"failures"`
	Duration          time.Duration `json:"duration"`
	FirstByteP95      time.Duration `json:"first_byte_p95"`
	TotalBytes        int64         `json:"total_bytes"`
	AverageThroughput float64       `json:"average_throughput_bps"`
	StatusCodes       map[int]int   `json:"status_codes"`
	TargetURL         string        `json:"target_url"`
	StartedAt         time.Time     `json:"started_at"`
	CompletedAt       time.Time     `json:"completed_at"`
	RangeRequests     int           `json:"range_requests,omitempty"`
	PartialContentOK  int           `json:"partial_content_ok,omitempty"`
	PlaybackSeekStep  int64         `json:"playback_seek_step_bytes,omitempty"`
	PlaybackRangeSize int64         `json:"playback_range_bytes,omitempty"`
}

type rungSummary struct {
	RungConcurrency int     `json:"rung_concurrency"`
	RateBPS         int64   `json:"rate_bps"`
	StreamBytes     int64   `json:"stream_bytes"`
	Summary         summary `json:"summary"`
}

type resultLine struct {
	Index         int           `json:"index"`
	StatusCode    int           `json:"status_code"`
	Bytes         int64         `json:"bytes"`
	Latency       time.Duration `json:"latency"`
	Duration      time.Duration `json:"duration"`
	Error         string        `json:"error,omitempty"`
	TargetURL     string        `json:"target_url"`
	StartedAt     time.Time     `json:"started_at"`
	CompletedAt   time.Time     `json:"completed_at"`
	Concurrency   int           `json:"concurrency"`
	RequestNumber int           `json:"request_number"`
	RangeHeader   string        `json:"range_header,omitempty"`
}

type scenarioFile struct {
	Mode              string `json:"mode"`
	Target            string `json:"target"`
	Requests          int    `json:"requests"`
	Concurrency       int    `json:"concurrency"`
	Timeout           string `json:"timeout"`
	Duration          string `json:"duration"`
	Rungs             string `json:"rungs"`
	RateBPS           int64  `json:"rate_bps"`
	StreamBytes       int64  `json:"stream_bytes"`
	Token             string `json:"token"`
	OutputDir         string `json:"output_dir"`
	LogFile           string `json:"log_file"`
	RangeStart        int64  `json:"range_start"`
	RangeBytes        int64  `json:"range_bytes"`
	SeekStepBytes     int64  `json:"seek_step_bytes"`
	MaxSeeksPerWorker int    `json:"max_seeks_per_worker"`
}

type runOptions struct {
	target            string
	timeout           time.Duration
	token             string
	rangeStart        int64
	rangeBytes        int64
	seekStepBytes     int64
	streamBytes       int64
	maxSeeksPerWorker int
}

func main() {
	mode := flag.String("mode", "once", "once/single 或 ladder/playback")
	target := flag.String("target", "http://127.0.0.1:18080/proxy/mapping-capacity-download-001/download/random", "压测目标 URL")
	requests := flag.Int("requests", 1, "固定请求总数；仅在未设置 duration 时生效")
	concurrency := flag.Int("concurrency", 1, "并发数")
	timeout := flag.Duration("timeout", 30*time.Second, "单请求超时")
	rungs := flag.String("rungs", "50,100,150,200", "ladder 模式并发阶梯")
	duration := flag.Duration("duration", 0, "持续压测时长；例如 5m")
	rateBPS := flag.Int64("rate-bps", 0, "给目标 URL 覆盖 rate_bps 查询参数")
	streamBytes := flag.Int64("stream-bytes", 0, "给目标 URL 覆盖 bytes 查询参数")
	token := flag.String("token", "dev-boundary-token-change-me", "Bearer Token")
	outputDir := flag.String("output-dir", "", "输出目录")
	logFile := flag.String("log-file", "", "日志文件")
	scenarioPath := flag.String("scenario-file", "", "JSON 场景文件路径")
	rangeStart := flag.Int64("range-start", 0, "起始偏移")
	rangeBytes := flag.Int64("range-bytes", 0, "每次请求字节数")
	seekStepBytes := flag.Int64("seek-step-bytes", 0, "每次 seek 步长")
	maxSeeksPerWorker := flag.Int("max-seeks-per-worker", 0, "每个 worker 最大 seek 次数")
	flag.Parse()
	if strings.TrimSpace(*scenarioPath) != "" {
		applyScenarioFile(*scenarioPath, mode, target, requests, concurrency, timeout, rungs, duration, rateBPS, streamBytes, token, outputDir, logFile, rangeStart, rangeBytes, seekStepBytes, maxSeeksPerWorker)
	}
	if *concurrency <= 0 {
		fmt.Fprintln(os.Stderr, "concurrency 必须为正数")
		os.Exit(2)
	}
	if *requests <= 0 {
		*requests = 1
	}
	if strings.TrimSpace(*outputDir) == "" {
		*outputDir = appsupport.DefaultArtifactDir("loadtest")
	}
	if err := appsupport.EnsureDir(*outputDir); err != nil {
		fmt.Fprintf(os.Stderr, "prepare output dir: %v\n", err)
		os.Exit(1)
	}
	resolvedLogFile := strings.TrimSpace(*logFile)
	if resolvedLogFile == "" {
		resolvedLogFile = filepath.Join(*outputDir, "loadtest.log")
	}
	logWriter, closer, err := appsupport.OpenTeeLogFile(resolvedLogFile, os.Stderr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open log file: %v\n", err)
		os.Exit(1)
	}
	defer closer.Close()
	logger := log.New(logWriter, "[loadtest] ", log.LstdFlags|log.Lmicroseconds)
	normalizedMode := normalizeMode(*mode)
	targetURL := decorateTargetURL(*target, *rateBPS, *streamBytes)
	logger.Printf("start mode=%s target=%s concurrency=%d requests=%d duration=%s range_bytes=%d seek_step_bytes=%d output_dir=%s", normalizedMode, targetURL, *concurrency, *requests, duration.String(), *rangeBytes, *seekStepBytes, *outputDir)
	runOpts := runOptions{target: targetURL, timeout: *timeout, token: *token, rangeStart: *rangeStart, rangeBytes: *rangeBytes, seekStepBytes: *seekStepBytes, streamBytes: *streamBytes, maxSeeksPerWorker: *maxSeeksPerWorker}
	if normalizedMode == "playback" && runOpts.rangeBytes <= 0 {
		runOpts.rangeBytes = 2 * 1024 * 1024
	}
	if normalizedMode == "playback" && runOpts.seekStepBytes <= 0 {
		runOpts.seekStepBytes = runOpts.rangeBytes
	}
	if normalizedMode == "ladder" || normalizedMode == "playback" {
		items, err := parseRungs(*rungs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "parse rungs: %v\n", err)
			os.Exit(2)
		}
		rungDuration := *duration
		if rungDuration <= 0 {
			rungDuration = 5 * time.Minute
		}
		results := make([]rungSummary, 0, len(items))
		for _, rung := range items {
			result, lines := runLoadDuration(rungDuration, rung, runOpts)
			result.Mode = normalizedMode
			results = append(results, rungSummary{RungConcurrency: rung, RateBPS: *rateBPS, StreamBytes: *streamBytes, Summary: result})
			if err := writeArtifacts(*outputDir, fmt.Sprintf("%s_%03d", normalizedMode, rung), result, lines); err != nil {
				fmt.Fprintf(os.Stderr, "write artifacts: %v\n", err)
				os.Exit(1)
			}
		}
		payload := map[string]any{"mode": normalizedMode, "target_url": targetURL, "output_dir": *outputDir, "results": results}
		if err := writeJSON(filepath.Join(*outputDir, normalizedMode+"_summary.json"), payload); err != nil {
			fmt.Fprintf(os.Stderr, "write ladder summary: %v\n", err)
			os.Exit(1)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
		return
	}
	var result summary
	var lines []resultLine
	if *duration > 0 {
		result, lines = runLoadDuration(*duration, *concurrency, runOpts)
	} else {
		result, lines = runLoadCount(*requests, *concurrency, runOpts)
	}
	result.Mode = normalizedMode
	if err := writeArtifacts(*outputDir, normalizedMode, result, lines); err != nil {
		fmt.Fprintf(os.Stderr, "write artifacts: %v\n", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(result)
}

func applyScenarioFile(path string, mode *string, target *string, requests *int, concurrency *int, timeout *time.Duration, rungs *string, duration *time.Duration, rateBPS *int64, streamBytes *int64, token *string, outputDir *string, logFile *string, rangeStart *int64, rangeBytes *int64, seekStepBytes *int64, maxSeeksPerWorker *int) {
	payload, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read scenario file: %v\n", err)
		os.Exit(1)
	}
	var scenario scenarioFile
	if err := json.Unmarshal(payload, &scenario); err != nil {
		fmt.Fprintf(os.Stderr, "parse scenario file: %v\n", err)
		os.Exit(1)
	}
	if strings.TrimSpace(scenario.Mode) != "" {
		*mode = scenario.Mode
	}
	if strings.TrimSpace(scenario.Target) != "" {
		*target = scenario.Target
	}
	if scenario.Requests > 0 {
		*requests = scenario.Requests
	}
	if scenario.Concurrency > 0 {
		*concurrency = scenario.Concurrency
	}
	if strings.TrimSpace(scenario.Timeout) != "" {
		parsed, err := time.ParseDuration(strings.TrimSpace(scenario.Timeout))
		if err != nil {
			fmt.Fprintf(os.Stderr, "parse scenario timeout: %v\n", err)
			os.Exit(1)
		}
		*timeout = parsed
	}
	if strings.TrimSpace(scenario.Duration) != "" {
		parsed, err := time.ParseDuration(strings.TrimSpace(scenario.Duration))
		if err != nil {
			fmt.Fprintf(os.Stderr, "parse scenario duration: %v\n", err)
			os.Exit(1)
		}
		*duration = parsed
	}
	if strings.TrimSpace(scenario.Rungs) != "" {
		*rungs = scenario.Rungs
	}
	if scenario.RateBPS > 0 {
		*rateBPS = scenario.RateBPS
	}
	if scenario.StreamBytes > 0 {
		*streamBytes = scenario.StreamBytes
	}
	if strings.TrimSpace(scenario.Token) != "" {
		*token = scenario.Token
	}
	if strings.TrimSpace(scenario.OutputDir) != "" {
		*outputDir = scenario.OutputDir
	}
	if strings.TrimSpace(scenario.LogFile) != "" {
		*logFile = scenario.LogFile
	}
	if scenario.RangeStart > 0 {
		*rangeStart = scenario.RangeStart
	}
	if scenario.RangeBytes > 0 {
		*rangeBytes = scenario.RangeBytes
	}
	if scenario.SeekStepBytes > 0 {
		*seekStepBytes = scenario.SeekStepBytes
	}
	if scenario.MaxSeeksPerWorker > 0 {
		*maxSeeksPerWorker = scenario.MaxSeeksPerWorker
	}
}
func normalizeMode(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "single", "once":
		return "once"
	case "ladder":
		return "ladder"
	case "playback":
		return "playback"
	default:
		return "once"
	}
}
func runLoadCount(requests int, concurrency int, opts runOptions) (summary, []resultLine) {
	jobs := make(chan int, requests)
	for i := 0; i < requests; i++ {
		jobs <- i
	}
	close(jobs)
	return runWorkers(concurrency, opts, func() (int, bool) { idx, ok := <-jobs; return idx, ok })
}
func runLoadDuration(duration time.Duration, concurrency int, opts runOptions) (summary, []resultLine) {
	if duration <= 0 {
		return runLoadCount(concurrency, concurrency, opts)
	}
	deadline := time.Now().Add(duration)
	var counter atomic.Int64
	return runWorkers(concurrency, opts, func() (int, bool) {
		if time.Now().After(deadline) {
			return 0, false
		}
		idx := int(counter.Add(1) - 1)
		return idx, true
	})
}
func runWorkers(concurrency int, opts runOptions, next func() (int, bool)) (summary, []resultLine) {
	client := &http.Client{Timeout: opts.timeout}
	startedAt := time.Now().UTC()
	latencies := make([]time.Duration, 0, max(16, concurrency))
	statusCodes := map[int]int{}
	lines := make([]resultLine, 0, max(16, concurrency))
	mu := sync.Mutex{}
	success, failures, requests, rangeRequests, partialContentOK := 0, 0, 0, 0, 0
	var totalBytes int64
	wg := sync.WaitGroup{}
	for worker := 0; worker < concurrency; worker++ {
		wg.Add(1)
		go func(workerIndex int) {
			defer wg.Done()
			workerSeeks := 0
			for {
				idx, ok := next()
				if !ok {
					return
				}
				if opts.maxSeeksPerWorker > 0 && workerSeeks >= opts.maxSeeksPerWorker {
					return
				}
				begin := time.Now()
				ctx, cancel := context.WithTimeout(context.Background(), opts.timeout)
				req, rangeHdr, err := buildRequest(ctx, opts, idx, workerIndex, workerSeeks)
				if err != nil {
					cancel()
					mu.Lock()
					requests++
					failures++
					lines = append(lines, resultLine{Index: idx, StartedAt: begin.UTC(), CompletedAt: time.Now().UTC(), TargetURL: opts.target, Concurrency: concurrency, RequestNumber: idx + 1, Error: err.Error(), RangeHeader: rangeHdr})
					mu.Unlock()
					continue
				}
				resp, err := client.Do(req)
				firstByteLatency := time.Since(begin)
				line := resultLine{Index: idx, StartedAt: begin.UTC(), TargetURL: opts.target, Concurrency: concurrency, RequestNumber: idx + 1, RangeHeader: rangeHdr}
				if err != nil {
					cancel()
					line.CompletedAt = time.Now().UTC()
					line.Error = err.Error()
					line.Latency = firstByteLatency
					line.Duration = time.Since(begin)
					mu.Lock()
					requests++
					failures++
					latencies = append(latencies, firstByteLatency)
					lines = append(lines, line)
					mu.Unlock()
					continue
				}
				bytesRead, copyErr := io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				cancel()
				line.CompletedAt = time.Now().UTC()
				line.StatusCode = resp.StatusCode
				line.Bytes = bytesRead
				line.Latency = firstByteLatency
				line.Duration = time.Since(begin)
				if copyErr != nil {
					line.Error = copyErr.Error()
				}
				mu.Lock()
				requests++
				statusCodes[resp.StatusCode]++
				totalBytes += bytesRead
				latencies = append(latencies, firstByteLatency)
				if rangeHdr != "" {
					rangeRequests++
					if resp.StatusCode == http.StatusPartialContent {
						partialContentOK++
					}
				}
				if copyErr == nil && resp.StatusCode >= 200 && resp.StatusCode < 400 {
					success++
				} else {
					failures++
				}
				lines = append(lines, line)
				mu.Unlock()
				workerSeeks++
			}
		}(worker)
	}
	wg.Wait()
	completedAt := time.Now().UTC()
	duration := completedAt.Sub(startedAt)
	throughput := 0.0
	if duration > 0 {
		throughput = float64(totalBytes*8) / duration.Seconds()
	}
	return summary{Requests: requests, Concurrency: concurrency, Success: success, Failures: failures, Duration: duration, FirstByteP95: percentile95(latencies), TotalBytes: totalBytes, AverageThroughput: throughput, StatusCodes: statusCodes, TargetURL: opts.target, StartedAt: startedAt, CompletedAt: completedAt, RangeRequests: rangeRequests, PartialContentOK: partialContentOK, PlaybackSeekStep: opts.seekStepBytes, PlaybackRangeSize: opts.rangeBytes}, lines
}
func buildRequest(ctx context.Context, opts runOptions, idx int, workerIndex int, workerSeek int) (*http.Request, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, opts.target, nil)
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(opts.token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(opts.token))
	}
	rangeHdr := buildRangeHeader(opts, idx, workerIndex, workerSeek)
	if rangeHdr != "" {
		req.Header.Set("Range", rangeHdr)
		req.Header.Set("X-SIPTunnel-Playback-Intent", "true")
	}
	return req, rangeHdr, nil
}
func buildRangeHeader(opts runOptions, idx int, workerIndex int, workerSeek int) string {
	if opts.rangeBytes <= 0 {
		return ""
	}
	seekIndex := int64(idx)
	if opts.maxSeeksPerWorker > 0 {
		seekIndex = int64(workerIndex*opts.maxSeeksPerWorker + workerSeek)
	}
	step := maxInt64(opts.seekStepBytes, opts.rangeBytes)
	start := opts.rangeStart + seekIndex*step
	if opts.streamBytes > 0 && start >= opts.streamBytes {
		start = start % opts.streamBytes
	}
	end := start + opts.rangeBytes - 1
	if opts.streamBytes > 0 && end >= opts.streamBytes {
		end = opts.streamBytes - 1
	}
	if end < start {
		end = start
	}
	return fmt.Sprintf("bytes=%d-%d", start, end)
}
func writeArtifacts(outputDir string, name string, result summary, lines []resultLine) error {
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(outputDir, name+"_summary.json"), result); err != nil {
		return err
	}
	file, err := os.Create(filepath.Join(outputDir, name+"_results.jsonl"))
	if err != nil {
		return err
	}
	defer file.Close()
	enc := json.NewEncoder(file)
	for _, line := range lines {
		if err := enc.Encode(line); err != nil {
			return err
		}
	}
	return nil
}
func writeJSON(path string, value any) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	enc := json.NewEncoder(file)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}
func decorateTargetURL(target string, rateBPS int64, streamBytes int64) string {
	parsed, err := url.Parse(strings.TrimSpace(target))
	if err != nil || parsed == nil {
		return target
	}
	query := parsed.Query()
	if rateBPS > 0 {
		query.Set("rate_bps", strconv.FormatInt(rateBPS, 10))
	}
	if streamBytes > 0 {
		query.Set("bytes", strconv.FormatInt(streamBytes, 10))
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}
func parseRungs(raw string) ([]int, error) {
	parts := strings.Split(raw, ",")
	items := make([]int, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		value, err := strconv.Atoi(trimmed)
		if err != nil || value <= 0 {
			return nil, fmt.Errorf("invalid rung %q", trimmed)
		}
		items = append(items, value)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("empty rungs")
	}
	return items, nil
}
func percentile95(values []time.Duration) time.Duration {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	index := int(float64(len(sorted)-1) * 0.95)
	return sorted[index]
}
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
