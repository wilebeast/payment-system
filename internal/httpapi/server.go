package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"payment-system/internal/domain"
	"payment-system/internal/repository"
	"payment-system/internal/service"
)

type Server struct {
	App *service.App
	Mux *http.ServeMux
}

func NewServer(app *service.App) *Server {
	s := &Server{App: app, Mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.Mux.HandleFunc("POST /business-orders", s.createBusinessOrder)
	s.Mux.HandleFunc("POST /payments", s.createPayment)
	s.Mux.HandleFunc("POST /payments/{pay_order_no}/success", s.markPaymentSuccess)
	s.Mux.HandleFunc("POST /payments/{pay_order_no}/close", s.closePayment)
	s.Mux.HandleFunc("POST /channel/payment-callbacks", s.paymentCallback)
	s.Mux.HandleFunc("POST /refunds", s.createRefund)
	s.Mux.HandleFunc("POST /refunds/{refund_order_no}/submit", s.submitRefund)
	s.Mux.HandleFunc("POST /refunds/{refund_order_no}/success", s.markRefundSuccess)
	s.Mux.HandleFunc("POST /channel/refund-callbacks", s.refundCallback)
	s.Mux.HandleFunc("POST /splits", s.createSplit)
	s.Mux.HandleFunc("POST /outbox/relay", s.relayOutbox)
	s.Mux.HandleFunc("GET /debug/state", s.debugState)
}

func (s *Server) createBusinessOrder(w http.ResponseWriter, r *http.Request) {
	var req service.CreateBusinessOrderRequest
	if !decode(w, r, &req) {
		return
	}
	order, err := s.App.Payment.CreateBusinessOrder(r.Context(), req)
	writeResult(w, order, err)
}

func (s *Server) createPayment(w http.ResponseWriter, r *http.Request) {
	var req service.CreatePaymentRequest
	if !decode(w, r, &req) {
		return
	}
	resp, err := s.App.Payment.CreatePayment(r.Context(), req)
	writeResult(w, resp, err)
}

func (s *Server) markPaymentSuccess(w http.ResponseWriter, r *http.Request) {
	payOrderNo := r.PathValue("pay_order_no")
	pay, err := s.App.Payment.MarkPaymentSuccess(r.Context(), payOrderNo, "manual/api")
	writeResult(w, pay, err)
}

func (s *Server) closePayment(w http.ResponseWriter, r *http.Request) {
	payOrderNo := r.PathValue("pay_order_no")
	pay, err := s.App.Payment.ClosePayment(r.Context(), payOrderNo)
	writeResult(w, pay, err)
}

func (s *Server) paymentCallback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChannelOrderNo string `json:"channel_order_no"`
		Status         string `json:"status"`
	}
	if !decode(w, r, &req) {
		return
	}
	pay, err := s.App.Payment.HandlePaymentCallback(r.Context(), req.ChannelOrderNo, strings.ToUpper(req.Status))
	writeResult(w, pay, err)
}

func (s *Server) createRefund(w http.ResponseWriter, r *http.Request) {
	var req service.CreateRefundRequest
	if !decode(w, r, &req) {
		return
	}
	refund, err := s.App.Refund.CreateRefund(r.Context(), req)
	writeResult(w, refund, err)
}

func (s *Server) submitRefund(w http.ResponseWriter, r *http.Request) {
	refundOrderNo := r.PathValue("refund_order_no")
	refund, err := s.App.Refund.SubmitRefundToChannel(r.Context(), refundOrderNo)
	writeResult(w, refund, err)
}

func (s *Server) markRefundSuccess(w http.ResponseWriter, r *http.Request) {
	refundOrderNo := r.PathValue("refund_order_no")
	refund, err := s.App.Refund.MarkRefundSuccess(r.Context(), refundOrderNo, "manual/api")
	writeResult(w, refund, err)
}

func (s *Server) refundCallback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChannelRefundNo string `json:"channel_refund_no"`
		Status          string `json:"status"`
	}
	if !decode(w, r, &req) {
		return
	}
	refund, err := s.App.Refund.HandleRefundCallback(r.Context(), req.ChannelRefundNo, strings.ToUpper(req.Status))
	writeResult(w, refund, err)
}

func (s *Server) createSplit(w http.ResponseWriter, r *http.Request) {
	var req service.CreateSplitRequest
	if !decode(w, r, &req) {
		return
	}
	split, err := s.App.Split.CreateSplit(r.Context(), req)
	writeResult(w, split, err)
}

func (s *Server) relayOutbox(w http.ResponseWriter, r *http.Request) {
	events, err := s.App.OutboxRelay.Relay(r.Context(), 100)
	writeResult(w, events, err)
}

func (s *Server) debugState(w http.ResponseWriter, r *http.Request) {
	var state *repository.State
	err := s.App.Store.View(r.Context(), func(tx *repository.Tx) error {
		state = tx.State
		return nil
	})
	writeResult(w, state, err)
}

func decode(w http.ResponseWriter, r *http.Request, dest any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(dest); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func writeResult(w http.ResponseWriter, payload any, err error) {
	w.Header().Set("content-type", "application/json")
	if err != nil {
		var domainErr domain.Error
		if errors.As(err, &domainErr) {
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(domainErr)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}
