// Package testwebhook, testler için gelen istekleri kaydeden sahte bir webhook alıcısıdır (Slack yerine).
package testwebhook

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// Reply, sıradaki isteğe verilecek yanıttır.
type Reply struct {
	Status int
	Body   string
	Header map[string]string
	Delay  time.Duration // yanıttan önce bekleme (istek iptal edilirse erken biter)
}

// Request, alınmış bir istektir.
type Request struct {
	Method, Path, ContentType string
	Body                      []byte
	At                        time.Time
}

type Server struct {
	URL string // sahte webhook adresi; yolu sır gibi görünür (bkz. Secret)

	mu       sync.Mutex
	requests []Request
	replies  []Reply
}

// Secret, URL'in hiçbir hata metninde ve logda görünmemesi gereken parçasıdır.
const Secret = "SECRETWEBHOOKTOKEN"

// Start, alıcıyı başlatır. replies sırayla kullanılır; bitince (ya da hiç verilmediyse) "200 ok" döner.
func Start(t *testing.T, replies ...Reply) *Server {
	t.Helper()
	s := &Server{replies: replies}
	srv := httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(srv.Close)
	s.URL = srv.URL + "/services/T000/B000/" + Secret
	return s
}

// Queue, sonraki isteklerin yanıtlarını ekler.
func (s *Server) Queue(replies ...Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replies = append(s.replies, replies...)
}

// Requests, şimdiye kadar alınan isteklerdir.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.requests = append(s.requests, Request{Method: r.Method, Path: r.URL.Path, ContentType: r.Header.Get("Content-Type"), Body: body, At: time.Now()})
	reply := Reply{Status: http.StatusOK, Body: "ok"}
	if len(s.replies) > 0 {
		reply, s.replies = s.replies[0], s.replies[1:]
	}
	s.mu.Unlock()
	if reply.Delay > 0 {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(reply.Delay):
		}
	}
	for k, v := range reply.Header {
		w.Header().Set(k, v)
	}
	w.WriteHeader(reply.Status)
	_, _ = io.WriteString(w, reply.Body)
}
