// Package joinpage は、登録リンクから開く Web ページ（確認と登録）を HTTP API のイベントとして扱う。
package joinpage

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"

	"github.com/aws/aws-lambda-go/events"

	"discord-minecraft-server/internal/allowlist"
)

const tokenPathParameter = "token"

type Handler struct {
	check    *allowlist.CheckLink
	register *allowlist.RegisterAddress
	logger   *slog.Logger
}

func NewHandler(check *allowlist.CheckLink, register *allowlist.RegisterAddress, logger *slog.Logger) *Handler {
	return &Handler{check: check, register: register, logger: logger}
}

// Handle は常に error を nil で返す。失敗は 500 のページにする。
func (h *Handler) Handle(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	return h.respond(ctx, req), nil
}

func (h *Handler) respond(ctx context.Context, req events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	source, err := netip.ParseAddr(req.RequestContext.HTTP.SourceIP)
	if err != nil {
		return renderMessage(pageNotIPv4)
	}
	source = source.Unmap()
	if !source.Is4() {
		return renderMessage(pageNotIPv4)
	}
	token := req.PathParameters[tokenPathParameter]
	switch req.RequestContext.HTTP.Method {
	case http.MethodGet:
		return h.confirm(ctx, token, source)
	case http.MethodPost:
		return h.registerSource(ctx, token, source)
	default:
		return renderMessage(pageNotFound)
	}
}

func (h *Handler) confirm(ctx context.Context, token string, source netip.Addr) events.APIGatewayV2HTTPResponse {
	valid, err := h.check.Execute(ctx, token)
	if err != nil {
		h.logger.Error("failed to check join link", "error", err.Error())
		return renderMessage(pageFailed)
	}
	if !valid {
		return renderMessage(pageLinkInvalid)
	}
	return render(http.StatusOK, confirmTemplate, confirmPage{SourceIP: source.String()})
}

func (h *Handler) registerSource(ctx context.Context, token string, source netip.Addr) events.APIGatewayV2HTTPResponse {
	registration, err := h.register.Execute(ctx, allowlist.RegisterRequest{Token: token, Source: source})
	if err != nil {
		h.logger.Error("failed to register address", "error", err.Error())
		return renderMessage(pageFailed)
	}
	switch registration.Outcome {
	case allowlist.OutcomeRegistered:
		return render(http.StatusOK, registeredTemplate, registeredPage{
			SourceIP:   registration.Permit.IP.String(),
			ExpiryDate: allowlist.FormatExpiryDate(registration.Permit.ExpiresAt()),
			Endpoint:   registration.Endpoint,
		})
	case allowlist.OutcomeServerNotRunning:
		return renderMessage(pageNotRunning)
	case allowlist.OutcomeLimitReached:
		return renderMessage(pageLimit)
	default:
		return renderMessage(pageLinkInvalid)
	}
}
