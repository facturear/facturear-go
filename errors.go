package facturear

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Error es la interfaz común a todos los errores del SDK. Sirve con errors.As.
type Error interface {
	error
	facturearError()
}

// ConfigError es un problema antes de mandar el pedido: falta la API key o un dato no se puede enviar.
type ConfigError struct{ Message string }

func (e *ConfigError) Error() string { return "facturear: " + e.Message }

// APIError es un error que respondió la API. Code es estable: usalo para decidir qué hacer.
type APIError struct {
	Status  int
	Code    string
	Message string
	// Resolution es qué conviene hacer, en palabras de la API.
	Resolution string
	// Details son los errores de validación, si los hay.
	Details any
	// Body es la respuesta completa. Queda vacío si no era JSON.
	Body map[string]any
	// IdempotencyKey es la clave del pedido, si llevaba una: reintentá con la misma.
	IdempotencyKey string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("facturear: %s (%d %s)", e.Message, e.Status, e.Code)
}

// ConnectionError es un pedido sin respuesta: se cortó la conexión, se acabó el tiempo o se canceló el contexto.
type ConnectionError struct {
	Host string
	// IdempotencyKey es la clave del pedido, si llevaba una: reintentá con la misma.
	IdempotencyKey string
	Err            error
}

func (e *ConnectionError) Error() string {
	return fmt.Sprintf("facturear: no hubo respuesta de %s: %v", e.Host, e.Err)
}

func (e *ConnectionError) Unwrap() error { return e.Err }

// InvoiceRejectedError es una factura que ARCA rechazó o que no pasó la validación.
// Corregila y mandala con una clave nueva.
type InvoiceRejectedError struct {
	Messages []string
	BatchID  string
	Item     BatchItem
	// IdempotencyKey es la clave con la que se mandó la factura rechazada.
	IdempotencyKey string
}

func (e *InvoiceRejectedError) Error() string {
	if len(e.Messages) == 0 {
		return "facturear: la factura fue rechazada"
	}
	return "facturear: " + strings.Join(e.Messages, "; ")
}

// BatchTimeoutError es un lote que no terminó en el tiempo pedido. La factura todavía puede salir
// autorizada: seguí el lote con Batches.Wait y no la emitas de nuevo con otra clave.
type BatchTimeoutError struct {
	BatchID string
	// IdempotencyKey es la clave con la que se mandó la factura. Queda vacía si se esperó el lote con Batches.Wait.
	IdempotencyKey string
	// Err es el motivo, si la espera se cortó por el contexto.
	Err error
}

func (e *BatchTimeoutError) Error() string {
	return fmt.Sprintf("facturear: el lote %s no terminó a tiempo. Seguilo con Batches.Wait y no emitas la factura de nuevo: todavía puede salir autorizada", e.BatchID)
}

func (e *BatchTimeoutError) Unwrap() error { return e.Err }

// WebhookSignatureError es un aviso que no se pudo verificar. No lo proceses.
type WebhookSignatureError struct{ Message string }

func (e *WebhookSignatureError) Error() string { return "facturear: " + e.Message }

func (*ConfigError) facturearError()           {}
func (*APIError) facturearError()              {}
func (*ConnectionError) facturearError()       {}
func (*InvoiceRejectedError) facturearError()  {}
func (*BatchTimeoutError) facturearError()     {}
func (*WebhookSignatureError) facturearError() {}

func newAPIError(res *Response, key string) *APIError {
	body := map[string]any{}
	if json.Unmarshal(res.Body, &body) != nil || body == nil {
		body = map[string]any{}
	}
	first := func(fallback string, names ...string) string {
		for _, name := range names {
			if value := body[name]; value != nil {
				return text(value)
			}
		}
		return fallback
	}
	return &APIError{
		Status:         res.Status,
		Code:           first(fmt.Sprintf("http_%d", res.Status), "code"),
		Message:        first(fmt.Sprintf("HTTP %d", res.Status), "detail", "message", "error"),
		Resolution:     first("", "resolution"),
		Details:        body["details"],
		Body:           body,
		IdempotencyKey: key,
	}
}

// unexpected es una respuesta 2xx que el SDK no entiende.
func unexpected(status int, message string) *APIError {
	return &APIError{Status: status, Code: fmt.Sprintf("http_%d", status), Message: message, Body: map[string]any{}}
}

// withKey pone en el error la clave con la que se encoló la factura: quien reintente tiene que hacerlo con esa.
func withKey(err error, key string) error {
	switch err := err.(type) {
	case *APIError:
		err.IdempotencyKey = key
	case *ConnectionError:
		err.IdempotencyKey = key
	case *BatchTimeoutError:
		err.IdempotencyKey = key
	case *InvoiceRejectedError:
		err.IdempotencyKey = key
	}
	return err
}

func text(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}
