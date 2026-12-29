package facturear

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// InvoicesService emite y consulta facturas. Se usa desde [Client].Invoices.
type InvoicesService struct{ client *Client }

// Create encola una factura. Responde enseguida, antes que ARCA: el resultado llega al lote o por webhook.
func (s *InvoicesService) Create(ctx context.Context, invoice CreateInvoice, options ...CallOption) (*Queued, error) {
	return s.client.queue(ctx, http.MethodPost, "/api/invoices", invoice, options)
}

// CreateBatch encola de 1 a 500 facturas en un lote. La clave vale para el lote entero.
func (s *InvoicesService) CreateBatch(ctx context.Context, invoices []CreateInvoice, options ...CallOption) (*Queued, error) {
	return s.client.queue(ctx, http.MethodPost, "/api/invoices", list(invoices), options)
}

// CreateAndWait emite una factura y espera a ARCA. Devuelve la factura autorizada, o un
// [InvoiceRejectedError] si la rechazó y un [BatchTimeoutError] si tarda más de lo pedido en [WithWait].
func (s *InvoicesService) CreateAndWait(ctx context.Context, invoice CreateInvoice, options ...CallOption) (*Invoice, error) {
	queued, err := s.Create(ctx, invoice, options...)
	if err != nil {
		return nil, err
	}
	return s.first(ctx, queued, options)
}

// ListInvoicesParams filtra [InvoicesService.List]. Los campos vacíos no se mandan.
type ListInvoicesParams struct {
	Page int
	// Limit va de 1 a 100.
	Limit  int
	Status InvoiceStatus
	Cuit   string
	CuitID string
	// Comprobante es el número, sin el punto de venta.
	Comprobante string
	Tipo        InvoiceType
	Receptor    string
	Search      string
}

// List busca facturas, de la más nueva a la más vieja.
func (s *InvoicesService) List(ctx context.Context, params ListInvoicesParams) (*InvoiceList, error) {
	query := pageQuery(params.Page, params.Limit)
	if params.Tipo != 0 {
		query.Set("tipo", strconv.Itoa(int(params.Tipo)))
	}
	for name, value := range map[string]string{
		"status": string(params.Status), "cuit": params.Cuit, "cuitId": params.CuitID,
		"comprobante": params.Comprobante, "receptor": params.Receptor, "search": params.Search,
	} {
		if value != "" {
			query.Set(name, value)
		}
	}
	var out InvoiceList
	if _, err := s.client.json(ctx, http.MethodGet, "/api/invoices", Request{Query: query}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Get trae una factura.
func (s *InvoicesService) Get(ctx context.Context, id string) (*Invoice, error) {
	var out Invoice
	if _, err := s.client.json(ctx, http.MethodGet, invoicePath(id), Request{}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PDF baja el PDF del comprobante.
func (s *InvoicesService) PDF(ctx context.Context, id string) ([]byte, error) {
	res, err := s.client.Do(ctx, http.MethodGet, invoicePath(id)+"/pdf", Request{Query: url.Values{"download": {"true"}}, Accept: "application/pdf"})
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}

// XML trae la respuesta de ARCA en XML.
func (s *InvoicesService) XML(ctx context.Context, id string) (string, error) {
	res, err := s.client.Do(ctx, http.MethodGet, invoicePath(id)+"/xml", Request{Accept: "application/xml"})
	if err != nil {
		return "", err
	}
	return string(res.Body), nil
}

// EmailParams es el mail que manda [InvoicesService.Email].
type EmailParams struct {
	// To tiene entre 1 y 5 direcciones.
	To      []string `json:"to"`
	Message string   `json:"message,omitempty"`
}

// EmailResult dice a quién se mandó el PDF.
type EmailResult struct {
	Sent bool     `json:"sent"`
	To   []string `json:"to"`
}

// Email manda el PDF por mail.
func (s *InvoicesService) Email(ctx context.Context, id string, email EmailParams) (*EmailResult, error) {
	var out EmailResult
	if _, err := s.client.json(ctx, http.MethodPost, invoicePath(id)+"/email", Request{Body: email}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Void anula la factura entera con una nota de crédito. En producción no se puede deshacer.
func (s *InvoicesService) Void(ctx context.Context, id string, options ...CallOption) (*Queued, error) {
	return s.client.queue(ctx, http.MethodPost, invoicePath(id)+"/credit-note", nil, options)
}

// VoidAndWait anula la factura y espera la nota de crédito autorizada.
func (s *InvoicesService) VoidAndWait(ctx context.Context, id string, options ...CallOption) (*Invoice, error) {
	queued, err := s.Void(ctx, id, options...)
	if err != nil {
		return nil, err
	}
	return s.first(ctx, queued, options)
}

// first espera el lote y trae su primera factura.
func (s *InvoicesService) first(ctx context.Context, queued *Queued, options []CallOption) (invoice *Invoice, err error) {
	defer func() { err = withKey(err, queued.IdempotencyKey) }()
	batch, err := s.client.Batches.Wait(ctx, queued.BatchID, options...)
	if err != nil {
		return nil, err
	}
	if len(batch.Items) == 0 {
		return nil, unexpected(http.StatusOK, "el lote "+queued.BatchID+" no tiene facturas")
	}
	item := batch.Items[0]
	var result struct {
		InvoiceID string `json:"invoiceId"`
	}
	_ = json.Unmarshal(item.ResponseBody, &result)
	if item.Status != BatchItemCompleted || result.InvoiceID == "" {
		return nil, &InvoiceRejectedError{Messages: ErrorMessagesOf(item), BatchID: queued.BatchID, Item: item}
	}
	return s.Get(ctx, result.InvoiceID)
}

// CAE es el código de autorización de ARCA y su vencimiento (AAAAMMDD).
type CAE struct {
	Code      string
	ExpiresAt string
}

// CAEOf devuelve el CAE de una factura, o nil si ARCA no la autorizó.
func CAEOf(invoice *Invoice) *CAE {
	if invoice == nil {
		return nil
	}
	response, _ := invoice.FeCabResp["FeDetResp"].(map[string]any)
	detail := response["FECAEDetResponse"]
	if rows, ok := detail.([]any); ok && len(rows) > 0 {
		detail = rows[0]
	}
	first, _ := detail.(map[string]any)
	if code := first["CAE"]; code != nil && code != "" {
		cae := &CAE{Code: text(code)}
		if expires := first["CAEFchVto"]; expires != nil {
			cae.ExpiresAt = text(expires)
		}
		return cae
	}
	return nil
}

func invoicePath(id string) string { return "/api/invoices/" + url.PathEscape(id) }

func pageQuery(page, limit int) url.Values {
	query := url.Values{}
	if page != 0 {
		query.Set("page", strconv.Itoa(page))
	}
	if limit != 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	return query
}

// list manda [] en lugar de null cuando no hay facturas.
func list(invoices []CreateInvoice) []CreateInvoice {
	if invoices == nil {
		return []CreateInvoice{}
	}
	return invoices
}
