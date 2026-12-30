package httpserver

import (
	"log/slog"
	"net/http"
)

// Router builds the whole HTTP handler tree.
//
// We deliberately use the standard library's http.ServeMux instead of Gin,
// Echo or chi. Since Go 1.22 the mux supports "METHOD /path/{param}"
// patterns, which covers everything an API needs — and net/http is now the
// most used web layer among Go developers (46% in the 2026 JetBrains survey,
// ahead of Gin). Fewer dependencies, no version churn, instantly readable by
// any Go developer reviewing your code.
func Router(log *slog.Logger, h *Handlers) http.Handler {
	mux := http.NewServeMux()

	// --- Infrastructure probes -------------------------------------------
	// Liveness:  "is the process up?"     -> restart me if I fail.
	// Readiness: "can I take traffic?"    -> pull me from the load balancer.
	// Keeping them separate is what Kubernetes expects.
	mux.HandleFunc("GET /healthz", h.Health)
	mux.HandleFunc("GET /readyz", h.Ready)

	// --- Public API ------------------------------------------------------
	// Versioned from day one. /api/v1 costs nothing now and saves a breaking
	// migration later.
	mux.HandleFunc("GET /api/v1/info", h.Info)

	// Phase 1 will add, under the same prefix:
	//   POST   /api/v1/endpoints
	//   GET    /api/v1/endpoints
	//   GET    /api/v1/endpoints/{endpointID}
	//   PATCH  /api/v1/endpoints/{endpointID}
	//   DELETE /api/v1/endpoints/{endpointID}
	//   POST   /api/v1/events
	//   GET    /api/v1/deliveries/{deliveryID}

	// --- Middleware chain -------------------------------------------------
	// Wrapping order is the REVERSE of execution order. Requests flow:
	//
	//   RequestID -> SecurityHeaders -> AccessLog -> Recoverer -> mux
	//
	// * RequestID first, so every layer below can read the id.
	// * AccessLog outside Recoverer, so a recovered panic still produces a
	//   log line with status 500 instead of vanishing.
	var handler http.Handler = mux
	handler = Recoverer(log)(handler)
	handler = AccessLog(log)(handler)
	handler = SecurityHeaders(handler)
	handler = RequestID(handler)
	return handler
}
