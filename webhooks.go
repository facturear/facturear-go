package facturear

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// WebhooksService administra los avisos. Se usa desde [Client].Webhooks.
type WebhooksService struct{ client *Client }

// List trae los webhooks de la cuenta.
func (s *WebhooksService) List(ctx context.Context) ([]Webhook, error) {
	var out []Webhook
	if _, err := s.client.json(ctx, http.MethodGet, "/api/webhooks", Request{}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Create necesita una clave de producción. Secret viene una sola vez: guardalo.
func (s *WebhooksService) Create(ctx context.Context, webhook CreateWebhook) (*Webhook, error) {
	return s.write(ctx, http.MethodPost, "/api/webhooks", webhook)
}

// Update cambia solo los campos que mandes.
func (s *WebhooksService) Update(ctx context.Context, id string, changes UpdateWebhook) (*Webhook, error) {
	return s.write(ctx, http.MethodPut, "/api/webhooks/"+url.PathEscape(id), changes)
}

// Delete borra un webhook.
func (s *WebhooksService) Delete(ctx context.Context, id string) error {
	_, err := s.client.Do(ctx, http.MethodDelete, "/api/webhooks/"+url.PathEscape(id), Request{})
	return err
}

func (s *WebhooksService) write(ctx context.Context, method, path string, body any) (*Webhook, error) {
	var out Webhook
	if _, err := s.client.json(ctx, method, path, Request{Body: body}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type verifyConfig struct {
	tolerance time.Duration
	now       time.Time
}

// VerifyOption ajusta [VerifyWebhook].
type VerifyOption func(*verifyConfig)

// WithTolerance es la antigüedad máxima del aviso. 0 la ignora. Por defecto, 300 segundos.
func WithTolerance(d time.Duration) VerifyOption { return func(c *verifyConfig) { c.tolerance = d } }

// WithNow fija la hora actual, para pruebas.
func WithNow(now time.Time) VerifyOption { return func(c *verifyConfig) { c.now = now } }

// VerifyWebhook verifica el header Facturear-Signature y devuelve el aviso.
// rawBody es el cuerpo tal como llegó, antes de convertirlo de JSON.
func VerifyWebhook[T ~string | ~[]byte](rawBody T, signature, secret string, options ...VerifyOption) (*WebhookPayload, error) {
	cfg := verifyConfig{tolerance: 300 * time.Second, now: time.Now()}
	for _, option := range options {
		option(&cfg)
	}
	if secret == "" {
		return nil, &WebhookSignatureError{"falta el secreto de firma (whsec_...)"}
	}
	var timestamp string
	var received []string
	for _, part := range strings.Split(signature, ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch {
		case key == "t" && value != "" && strings.Trim(value, "0123456789") == "":
			timestamp = value
		case key == "v1" && value != "":
			received = append(received, value)
		}
	}
	if timestamp == "" || len(received) == 0 {
		return nil, &WebhookSignatureError{"el header Facturear-Signature falta o está mal formado"}
	}

	body := []byte(rawBody)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	expected := mac.Sum(nil)
	matches := false
	for _, value := range received {
		candidate, err := hex.DecodeString(value)
		matches = matches || err == nil && hmac.Equal(candidate, expected)
	}
	if !matches {
		return nil, &WebhookSignatureError{"la firma no coincide"}
	}

	if cfg.tolerance > 0 {
		seconds, err := strconv.ParseInt(timestamp, 10, 64)
		if age := cfg.now.Sub(time.Unix(seconds, 0)); err != nil || age > cfg.tolerance || age < -cfg.tolerance {
			return nil, &WebhookSignatureError{"el aviso está fuera del tiempo permitido"}
		}
	}
	var payload WebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, &WebhookSignatureError{"el aviso no es JSON válido"}
	}
	return &payload, nil
}
