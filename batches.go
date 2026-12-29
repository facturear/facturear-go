package facturear

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// BatchesService sigue y completa lotes. Se usa desde [Client].Batches.
type BatchesService struct{ client *Client }

// Get trae un lote con sus facturas.
func (s *BatchesService) Get(ctx context.Context, id string) (*Batch, error) {
	var out Batch
	if _, err := s.client.json(ctx, http.MethodGet, batchPath(id), Request{}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListBatchesParams pagina [BatchesService.List]. Los campos vacíos no se mandan.
type ListBatchesParams struct {
	Page int
	// Limit va de 1 a 100.
	Limit int
}

// List trae los lotes, del más nuevo al más viejo.
func (s *BatchesService) List(ctx context.Context, params ListBatchesParams) (*BatchList, error) {
	var out BatchList
	if _, err := s.client.json(ctx, http.MethodGet, "/api/invoices/batches", Request{Query: pageQuery(params.Page, params.Limit)}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Add agrega facturas a un lote que todavía no terminó.
func (s *BatchesService) Add(ctx context.Context, id string, invoices []CreateInvoice, options ...CallOption) (*Queued, error) {
	return s.client.queue(ctx, http.MethodPatch, batchPath(id), list(invoices), options)
}

// RetriedItem es la respuesta de [BatchesService.RetryItem].
type RetriedItem struct {
	Success          bool            `json:"success"`
	Message          string          `json:"message"`
	ItemID           string          `json:"itemId"`
	NewStatus        BatchItemStatus `json:"newStatus"`
	ManualRetryCount int             `json:"manualRetryCount"`
}

// RetryItem vuelve a encolar un ítem en error, con los mismos datos. Hasta 5 veces por ítem.
func (s *BatchesService) RetryItem(ctx context.Context, batchID, itemID string) (*RetriedItem, error) {
	var out RetriedItem
	if _, err := s.client.json(ctx, http.MethodPost, batchPath(batchID)+"/items/"+url.PathEscape(itemID)+"/retry", Request{}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Wait espera a que el lote termine, con o sin errores. Si se acaba el tiempo o se cancela el
// contexto, devuelve un [BatchTimeoutError] con el lote.
func (s *BatchesService) Wait(ctx context.Context, id string, options ...CallOption) (*Batch, error) {
	cfg := newCallConfig(options)
	deadline := time.Now().Add(cfg.wait)
	for {
		batch, err := s.Get(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return nil, &BatchTimeoutError{BatchID: id, Err: ctx.Err()}
			}
			return nil, err
		}
		if batch.Status != BatchPending && batch.Status != BatchProcessing {
			return batch, nil
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil, &BatchTimeoutError{BatchID: id}
		}
		if err := sleep(ctx, min(cfg.poll, left)); err != nil {
			return nil, &BatchTimeoutError{BatchID: id, Err: err}
		}
	}
}

// ErrorMessagesOf dice por qué falló un ítem de un lote.
func ErrorMessagesOf(item BatchItem) []string {
	var body struct {
		ErrorMessages any `json:"errorMessages"`
		Error         any `json:"error"`
	}
	if json.Unmarshal(item.ResponseBody, &body) != nil {
		return nil
	}
	if messages := messagesIn(body.ErrorMessages); len(messages) > 0 {
		return messages
	}
	return messagesIn(body.Error)
}

func messagesIn(reason any) []string {
	switch reason := reason.(type) {
	case nil:
		return nil
	case string:
		if reason == "" {
			return nil
		}
	case []any:
		var messages []string
		for _, entry := range reason {
			messages = append(messages, text(entry))
		}
		return messages
	}
	return []string{text(reason)}
}

func batchPath(id string) string { return "/api/invoices/batches/" + url.PathEscape(id) }
