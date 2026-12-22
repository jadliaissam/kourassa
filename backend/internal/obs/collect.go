package obs

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// PoolStats is the request pool's state (pgxpool.Stat), kept free of the
// driver so this package needs none.
type PoolStats struct {
	Total, Acquired, Idle, Max int32
	AcquireCount, EmptyAcquire int64
	AcquireWait                time.Duration
}

// Sources are the readings taken at each scrape. A nil one is left out.
type Sources struct {
	// Version (release number), Revision (git sha) and Env (production,
	// test...) label kourassa_build_info.
	Version, Revision, Env string
	// Start is when the process started.
	Start time.Time
	// Ping checks the database (kourassa_db_up).
	Ping func(context.Context) error
	// Pool reads the request pool's state.
	Pool func() PoolStats
	// DBSize reads the database's size in bytes.
	DBSize func(context.Context) (int64, error)
	// WebSockets counts the open WebSocket connections.
	WebSockets func() int
	// Metrics: nil is Default.
	Metrics *Metrics
}

// scrapeTimeout bounds each database reading of a scrape.
const scrapeTimeout = 2 * time.Second

// MetricsHandler serves GET /metrics in the Prometheus text format, on the
// internal metrics listener only (METRICS_ADDR): never through the web nginx.
func MetricsHandler(src Sources) http.Handler {
	m := src.Metrics
	if m == nil {
		m = Default
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		e := newExpo(w)
		writeSources(r.Context(), e, src)
		m.writeTo(e)
		writeRuntime(e)
		writeProcess(e)
		if err := e.flush(); err != nil {
			slog.DebugContext(r.Context(), "metrics: write failed", "err", err)
		}
	})
}

func writeSources(ctx context.Context, e *expo, src Sources) {
	e.gauge("kourassa_build_info", "Release running: version, git revision, environment and Go version (always 1).", 1,
		"version", orDash(src.Version), "revision", orDash(src.Revision), "env", orDash(src.Env), "go_version", runtime.Version())
	if !src.Start.IsZero() {
		e.gauge("kourassa_start_time_seconds", "Process start, in Unix seconds.", float64(src.Start.Unix()))
	}
	e.gauge("kourassa_up", "The API answers its metrics (always 1).", 1)
	if src.Ping != nil {
		up := 1.0
		pctx, cancel := context.WithTimeout(ctx, scrapeTimeout)
		if err := src.Ping(pctx); err != nil {
			up = 0
		}
		cancel()
		e.gauge("kourassa_db_up", "The database answers a ping within 2 s (1) or not (0).", up)
	}
	if src.Pool != nil {
		s := src.Pool()
		e.gauge("kourassa_db_pool_max_conns", "Request pool size limit (DB_MAX_CONNS).", float64(s.Max))
		e.gauge("kourassa_db_pool_total_conns", "Open connections in the request pool.", float64(s.Total))
		e.gauge("kourassa_db_pool_acquired_conns", "Connections in use by requests and jobs.", float64(s.Acquired))
		e.gauge("kourassa_db_pool_idle_conns", "Idle connections in the request pool.", float64(s.Idle))
		e.counter("kourassa_db_pool_acquires_total", "Connections handed out by the pool.", float64(s.AcquireCount))
		e.counter("kourassa_db_pool_empty_acquires_total", "Acquires that had to wait for a connection (pool exhausted).", float64(s.EmptyAcquire))
		e.counter("kourassa_db_pool_acquire_wait_seconds_total", "Time spent waiting for a connection.", s.AcquireWait.Seconds())
	}
	if src.DBSize != nil {
		sctx, cancel := context.WithTimeout(ctx, scrapeTimeout)
		n, err := src.DBSize(sctx)
		cancel()
		if err == nil {
			e.gauge("kourassa_db_size_bytes", "Size of the database on disk.", float64(n))
		}
	}
	if src.WebSockets != nil {
		e.gauge("kourassa_websocket_connections", "Open WebSocket connections (live pages).", float64(src.WebSockets()))
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func writeRuntime(e *expo) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	e.gauge("go_goroutines", "Goroutines that currently exist.", float64(runtime.NumGoroutine()))
	e.gauge("go_memstats_heap_alloc_bytes", "Heap bytes allocated and in use.", float64(ms.HeapAlloc))
	e.gauge("go_memstats_heap_inuse_bytes", "Heap bytes in in-use spans.", float64(ms.HeapInuse))
	e.gauge("go_memstats_sys_bytes", "Bytes obtained from the system.", float64(ms.Sys))
	e.counter("go_gc_cycles_total", "Completed GC cycles.", float64(ms.NumGC))
	e.counter("go_gc_pause_seconds_total", "Total stop-the-world GC pause time.", float64(ms.PauseTotalNs)/1e9)
	e.gauge("go_gomaxprocs", "GOMAXPROCS.", float64(runtime.GOMAXPROCS(0)))
}

// writeProcess reads the process's CPU time, memory and open files from
// /proc (Linux, as in the image); elsewhere it writes nothing.
func writeProcess(e *expo) {
	if data, err := os.ReadFile("/proc/self/stat"); err == nil {
		// Fields after the command name, which is in parentheses.
		if i := strings.LastIndexByte(string(data), ')'); i > 0 {
			f := strings.Fields(string(data[i+1:]))
			// utime and stime are fields 14 and 15 of stat (11 and 12 here),
			// rss is field 24 (21 here), in pages.
			if len(f) > 21 {
				const ticks = 100 // USER_HZ on Linux
				ut, _ := strconv.ParseFloat(f[11], 64)
				st, _ := strconv.ParseFloat(f[12], 64)
				e.counter("process_cpu_seconds_total", "User and system CPU time spent.", (ut+st)/ticks)
				if rss, err := strconv.ParseFloat(f[21], 64); err == nil {
					e.gauge("process_resident_memory_bytes", "Resident memory size.", rss*float64(os.Getpagesize()))
				}
			}
		}
	}
	if ents, err := os.ReadDir("/proc/self/fd"); err == nil {
		e.gauge("process_open_fds", "Open file descriptors (connections included).", float64(len(ents)))
	}
}
