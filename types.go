package facturear

import "encoding/json"

// Los tipos siguen https://www.facture.ar/openapi.json

// Environment es el entorno de una factura.
type Environment string

const (
	Production   Environment = "production"
	Homologation Environment = "homologation"
)

// InvoiceType es el código de ARCA del tipo de comprobante.
type InvoiceType int

const (
	InvoiceTypeFacturaA     InvoiceType = 1
	InvoiceTypeNotaDebitoA  InvoiceType = 2
	InvoiceTypeNotaCreditoA InvoiceType = 3
	InvoiceTypeFacturaB     InvoiceType = 6
	InvoiceTypeNotaDebitoB  InvoiceType = 7
	InvoiceTypeNotaCreditoB InvoiceType = 8
	InvoiceTypeFacturaC     InvoiceType = 11
	InvoiceTypeNotaDebitoC  InvoiceType = 12
	InvoiceTypeNotaCreditoC InvoiceType = 13
	InvoiceTypeFacturaE     InvoiceType = 19
	InvoiceTypeNotaDebitoE  InvoiceType = 20
	InvoiceTypeNotaCreditoE InvoiceType = 21
)

// DocType es el código de ARCA del documento del receptor.
type DocType int

const (
	DocTypeCUIT            DocType = 80
	DocTypeCUIL            DocType = 86
	DocTypeDNI             DocType = 96
	DocTypeConsumidorFinal DocType = 99
)

// IvaRate es el código de ARCA de una alícuota de IVA.
type IvaRate int

const (
	IvaRate0    IvaRate = 3
	IvaRate10_5 IvaRate = 4
	IvaRate21   IvaRate = 5
	IvaRate27   IvaRate = 6
	IvaRate5    IvaRate = 8
	IvaRate2_5  IvaRate = 9
)

// CondicionVenta es la condición de venta que se imprime en el comprobante.
type CondicionVenta string

const (
	CondicionVentaContado         CondicionVenta = "contado"
	CondicionVentaCuentaCorriente CondicionVenta = "cuenta_corriente"
	CondicionVentaTarjetaDebito   CondicionVenta = "tarjeta_debito"
	CondicionVentaTarjetaCredito  CondicionVenta = "tarjeta_credito"
	CondicionVentaTransferencia   CondicionVenta = "transferencia"
	CondicionVentaCheque          CondicionVenta = "cheque"
	CondicionVentaOtra            CondicionVenta = "otra"
)

// CreateInvoice es una factura para emitir. Solo ImpTotal es obligatorio: los campos vacíos no se
// mandan y salen de la configuración del CUIT.
type CreateInvoice struct {
	// ImpTotal es el total, con IVA y tributos incluidos.
	ImpTotal float64 `json:"impTotal"`
	// Cuit es el emisor. Si no se manda, se usa el CUIT por defecto de la cuenta.
	Cuit        string `json:"cuit,omitempty"`
	CuitID      string `json:"cuitId,omitempty"`
	Description string `json:"description,omitempty"`
	// DocTipo es, por defecto, consumidor final.
	DocTipo DocType `json:"docTipo,omitempty"`
	DocNro  int64   `json:"docNro,omitempty"`
	// CondicionIVAReceptorID es 1 responsable inscripto, 5 consumidor final, 6 monotributo.
	CondicionIVAReceptorID int            `json:"condicionIVAReceptorId,omitempty"`
	ClientName             string         `json:"clientName,omitempty"`
	ClientAddress          string         `json:"clientAddress,omitempty"`
	CondicionVenta         CondicionVenta `json:"condicionVenta,omitempty"`
	// EmailTo recibe el PDF cuando ARCA autoriza (hasta 5 mails).
	EmailTo     []string    `json:"emailTo,omitempty"`
	InvoiceType InvoiceType `json:"invoiceType,omitempty"`
	PtoVta      int         `json:"ptoVta,omitempty"`
	// Concepto es 1 productos, 2 servicios, 3 los dos.
	Concepto int `json:"concepto,omitempty"`
	// CbteFch es la fecha del comprobante, AAAAMMDD.
	CbteFch      string `json:"cbteFch,omitempty"`
	FchServDesde string `json:"fchServDesde,omitempty"`
	FchServHasta string `json:"fchServHasta,omitempty"`
	FchVtoPago   string `json:"fchVtoPago,omitempty"`
	// MonID es la moneda, código de ARCA: PES, DOL, 060 (euro).
	MonID    string  `json:"monId,omitempty"`
	MonCotiz float64 `json:"monCotiz,omitempty"`
	// Export son los datos del cliente del exterior, para la Factura E.
	Export     *ExportData `json:"export,omitempty"`
	ImpNeto    float64     `json:"impNeto,omitempty"`
	ImpIVA     float64     `json:"impIVA,omitempty"`
	ImpTrib    float64     `json:"impTrib,omitempty"`
	ImpTotConc float64     `json:"impTotConc,omitempty"`
	ImpOpEx    float64     `json:"impOpEx,omitempty"`
	// Iva es el desglose por alícuota.
	Iva         []Iva        `json:"iva,omitempty"`
	Tributos    []Tributo    `json:"tributos,omitempty"`
	Opcionales  []Opcional   `json:"opcionales,omitempty"`
	Compradores []Comprador  `json:"compradores,omitempty"`
	PeriodoAsoc *PeriodoAsoc `json:"periodoAsoc,omitempty"`
	Actividades []Actividad  `json:"actividades,omitempty"`
	// Items son los renglones que se imprimen.
	Items []InvoiceLine `json:"items,omitempty"`
	// CbtesAsoc son los comprobantes asociados: ARCA los exige en notas de crédito y débito.
	CbtesAsoc []CbteAsoc `json:"cbtesAsoc,omitempty"`
}

// ExportData son los datos del cliente del exterior, para la Factura E.
type ExportData struct {
	// Kind es 1 bienes, 2 servicios, 4 otros.
	Kind int `json:"kind,omitempty"`
	// Country es el código de país de ARCA (212 es Estados Unidos).
	Country int `json:"country"`
	// CountryCuit es el CUIT país de ARCA.
	CountryCuit   int64  `json:"countryCuit"`
	TaxID         string `json:"taxId,omitempty"`
	ClientAddress string `json:"clientAddress"`
	// Language es 1 español, 2 inglés, 3 portugués.
	Language        int    `json:"language,omitempty"`
	PaymentDate     string `json:"paymentDate,omitempty"`
	PaymentTerms    string `json:"paymentTerms,omitempty"`
	Incoterms       string `json:"incoterms,omitempty"`
	IncotermsDetail string `json:"incotermsDetail,omitempty"`
	// Permit es S o N.
	Permit             string `json:"permit,omitempty"`
	PaidInSameCurrency *bool  `json:"paidInSameCurrency,omitempty"`
	CommercialNotes    string `json:"commercialNotes,omitempty"`
}

// Iva es el IVA de una alícuota.
type Iva struct {
	ID      IvaRate `json:"id"`
	BaseImp float64 `json:"baseImp"`
	Importe float64 `json:"importe"`
}

// Tributo es una percepción u otro impuesto.
type Tributo struct {
	ID      int     `json:"id"`
	Desc    string  `json:"desc"`
	BaseImp float64 `json:"baseImp"`
	Alic    float64 `json:"alic"`
	Importe float64 `json:"importe"`
}

// Opcional es un dato opcional de ARCA, por ejemplo el CBU de una factura de crédito MiPyME.
type Opcional struct {
	ID    string `json:"id"`
	Valor string `json:"valor"`
}

// Comprador es uno de los receptores que comparten el comprobante.
type Comprador struct {
	DocTipo    DocType `json:"docTipo"`
	DocNro     int64   `json:"docNro"`
	Porcentaje float64 `json:"porcentaje"`
}

// PeriodoAsoc es el período al que se refiere una nota de crédito o débito, AAAAMMDD.
type PeriodoAsoc struct {
	FchDesde string `json:"fchDesde"`
	FchHasta string `json:"fchHasta"`
}

// Actividad es un código de actividad del emisor.
type Actividad struct {
	ID int `json:"id"`
}

// InvoiceLine es un renglón del comprobante.
type InvoiceLine struct {
	Description string  `json:"description"`
	Quantity    float64 `json:"quantity"`
	UnitPrice   float64 `json:"unitPrice"`
	// Discount es el porcentaje de descuento, de 0 a 100.
	Discount float64 `json:"discount"`
	// IvaRate es el porcentaje de IVA. En comprobantes C va 0.
	IvaRate  float64 `json:"ivaRate"`
	Subtotal float64 `json:"subtotal"`
}

// CbteAsoc es un comprobante asociado.
type CbteAsoc struct {
	Tipo    InvoiceType `json:"tipo"`
	PtoVta  int         `json:"ptoVta"`
	Nro     int64       `json:"nro"`
	Cuit    string      `json:"cuit,omitempty"`
	CbteFch string      `json:"cbteFch,omitempty"`
}

// Queued es la respuesta al encolar facturas o una anulación.
type Queued struct {
	Status  string `json:"status"`
	BatchID string `json:"batchId"`
	Batch   bool   `json:"batch"`
	Count   int    `json:"count"`
	Message string `json:"message"`
	// Voids es la factura que se anula, por ejemplo "Factura C 0003-00000012". Solo viene al anular.
	Voids string `json:"voids"`
	// IdempotencyKey es la clave con la que se mandó. Guardala: reenviar con la misma no duplica la factura.
	IdempotencyKey string `json:"-"`
	// Replayed es true si es la respuesta guardada de un pedido anterior con la misma clave.
	Replayed bool `json:"-"`
}

// InvoiceStatus es el estado de una factura.
type InvoiceStatus string

const (
	InvoiceSuccess    InvoiceStatus = "success"
	InvoiceError      InvoiceStatus = "error"
	InvoiceProcessing InvoiceStatus = "processing"
)

// Cuit es el emisor de una factura.
type Cuit struct {
	ID     string `json:"id"`
	Number string `json:"number"`
}

// Invoice es una factura emitida.
type Invoice struct {
	ID            string        `json:"id"`
	Environment   Environment   `json:"environment"`
	Status        InvoiceStatus `json:"status"`
	Amount        float64       `json:"amount"`
	VoucherNumber int64         `json:"voucherNumber"`
	PtoVta        int           `json:"ptoVta"`
	InvoiceType   InvoiceType   `json:"invoiceType"`
	Description   string        `json:"description"`
	ErrorMessage  string        `json:"errorMessage"`
	// FeCAEReq es lo que se mandó a ARCA.
	FeCAEReq map[string]any `json:"feCAEReq"`
	// FeCabResp es lo que respondió ARCA. Para el CAE, usá [CAEOf].
	FeCabResp map[string]any `json:"feCabResp"`
	Cuit      Cuit           `json:"cuit"`
	// VoidedBy es la nota de crédito que la anuló, si hay una. Solo viene en [InvoicesService.List].
	VoidedBy  string `json:"voidedBy"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	// Raw es la respuesta completa, con los campos que el SDK no conoce.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON lee la factura y guarda el original en Raw.
func (i *Invoice) UnmarshalJSON(data []byte) error {
	type plain Invoice
	if err := json.Unmarshal(data, (*plain)(i)); err != nil {
		return err
	}
	i.Raw = append(json.RawMessage(nil), data...)
	return nil
}

// Pagination es la página de una lista.
type Pagination struct {
	Page        int  `json:"page"`
	Limit       int  `json:"limit"`
	TotalCount  int  `json:"totalCount"`
	TotalPages  int  `json:"totalPages"`
	HasNextPage bool `json:"hasNextPage"`
	HasPrevPage bool `json:"hasPrevPage"`
}

// InvoiceList es una página de facturas.
type InvoiceList struct {
	Invoices   []Invoice  `json:"invoices"`
	Pagination Pagination `json:"pagination"`
}

// BatchList es una página de lotes, como los manda la API.
type BatchList struct {
	Batches    []map[string]any `json:"batches"`
	Pagination Pagination       `json:"pagination"`
}

// BatchItemStatus es el estado de una factura dentro de un lote.
type BatchItemStatus string

const (
	BatchItemPending    BatchItemStatus = "pending"
	BatchItemProcessing BatchItemStatus = "processing"
	BatchItemCompleted  BatchItemStatus = "completed"
	BatchItemError      BatchItemStatus = "error"
)

// BatchItem es una factura dentro de un lote.
type BatchItem struct {
	ID          string          `json:"id"`
	Status      BatchItemStatus `json:"status"`
	Order       int             `json:"order"`
	RequestBody json.RawMessage `json:"requestBody"`
	// ResponseBody es el resultado. Si falló, usá [ErrorMessagesOf].
	ResponseBody json.RawMessage `json:"responseBody"`
	Cuit         *Cuit           `json:"cuit"`
}

// BatchStatus es el estado de un lote.
type BatchStatus string

const (
	BatchPending             BatchStatus = "pending"
	BatchProcessing          BatchStatus = "processing"
	BatchCompleted           BatchStatus = "completed"
	BatchCompletedWithErrors BatchStatus = "completed_with_errors"
	BatchFailed              BatchStatus = "error"
)

// Batch es un lote de facturas.
type Batch struct {
	ID              string      `json:"id"`
	Status          BatchStatus `json:"status"`
	TotalItems      int         `json:"totalItems"`
	ProcessedItems  int         `json:"processedItems"`
	SuccessfulItems int         `json:"successfulItems"`
	FailedItems     int         `json:"failedItems"`
	Environment     Environment `json:"environment"`
	Items           []BatchItem `json:"items"`
	CreatedAt       string      `json:"createdAt"`
	UpdatedAt       string      `json:"updatedAt"`
}

// WebhookEvent es un tipo de aviso.
type WebhookEvent string

const (
	EventInvoiceCompleted    WebhookEvent = "invoice.completed"
	EventInvoiceFailed       WebhookEvent = "invoice.failed"
	EventBatchCompleted      WebhookEvent = "batch.completed"
	EventDraftReviewRequired WebhookEvent = "draft.review_required"
	EventDFEMessageReceived  WebhookEvent = "dfe.message.received"
	EventTaxAccountUpdated   WebhookEvent = "tax_account.updated"
)

// Webhook es una dirección que recibe avisos.
type Webhook struct {
	ID       string            `json:"id"`
	URL      string            `json:"url"`
	Events   []WebhookEvent    `json:"events"`
	Headers  map[string]string `json:"headers"`
	IsActive bool              `json:"isActive"`
	// Secret firma los avisos. Viene una sola vez, al crear el webhook: guardalo.
	Secret string `json:"secret"`
}

// CreateWebhook son los datos de un webhook nuevo.
type CreateWebhook struct {
	URL     string            `json:"url"`
	Events  []WebhookEvent    `json:"events"`
	Headers map[string]string `json:"headers,omitempty"`
}

// UpdateWebhook son los cambios a un webhook. Los campos vacíos no se tocan.
type UpdateWebhook struct {
	URL    string
	Events []WebhookEvent
	// Headers reemplaza los headers. Un mapa vacío los borra; nil no los toca.
	Headers  map[string]string
	IsActive *bool
}

// MarshalJSON manda solo lo que cambia.
func (u UpdateWebhook) MarshalJSON() ([]byte, error) {
	changes := map[string]any{}
	if u.URL != "" {
		changes["url"] = u.URL
	}
	if u.Events != nil {
		changes["events"] = u.Events
	}
	if len(u.Headers) > 0 {
		changes["headers"] = u.Headers
	} else if u.Headers != nil {
		changes["headers"] = nil
	}
	if u.IsActive != nil {
		changes["isActive"] = *u.IsActive
	}
	return json.Marshal(changes)
}

// WebhookPayload es lo que llega a tu servidor.
type WebhookPayload struct {
	// ID es el mismo en cada reintento: usalo para no procesar dos veces el mismo evento.
	ID          string       `json:"id"`
	Event       WebhookEvent `json:"event"`
	Environment Environment  `json:"environment"`
	Timestamp   string       `json:"timestamp"`
	// Raw es el aviso completo, con los campos propios de cada evento.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON lee el aviso y guarda el original en Raw.
func (p *WebhookPayload) UnmarshalJSON(data []byte) error {
	type plain WebhookPayload
	if err := json.Unmarshal(data, (*plain)(p)); err != nil {
		return err
	}
	p.Raw = append(json.RawMessage(nil), data...)
	return nil
}

func (q *Queued) complete() bool  { return q.BatchID != "" }
func (i *Invoice) complete() bool { return i.ID != "" }
func (b *Batch) complete() bool   { return b.ID != "" && b.Status != "" }
func (w *Webhook) complete() bool { return w.ID != "" }
