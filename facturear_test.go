// Corre contra testdata/mock_server.py (python3 testdata/mock_server.py) o la URL de FACTUREAR_TEST_BASE_URL.
package facturear_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/facturear/facturear-go"
)

var (
	ctx  = context.Background()
	poll = facturear.WithPoll(10 * time.Millisecond)
)

func client(t *testing.T, options ...facturear.Option) *facturear.Client {
	t.Helper()
	baseURL := os.Getenv("FACTUREAR_TEST_BASE_URL")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8765"
	}
	api, err := facturear.New(append([]facturear.Option{facturear.WithAPIKey("test_sk_mock"), facturear.WithBaseURL(baseURL)}, options...)...)
	check(t, err)
	return api
}

// unique arma una clave distinta en cada corrida: el mock recuerda las anteriores.
func unique(prefix string) string { return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano()) }

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func apiError(t *testing.T, err error, status int, code string) *facturear.APIError {
	t.Helper()
	var apiErr *facturear.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("got %v, want APIError", err)
	}
	equal(t, []any{apiErr.Status, apiErr.Code}, []any{status, code})
	return apiErr
}

func TestEmiteYEsperaElCAE(t *testing.T) {
	api := client(t)
	invoice, err := api.Invoices.CreateAndWait(ctx, facturear.CreateInvoice{ImpTotal: 15000, Description: "Clase de guitarra"}, poll)
	check(t, err)
	equal(t, invoice.Status, facturear.InvoiceSuccess)
	equal(t, facturear.CAEOf(invoice), &facturear.CAE{Code: "75123456789012", ExpiresAt: "20270110"})
	again, err := api.Invoices.Get(ctx, invoice.ID)
	check(t, err)
	equal(t, again, invoice)
}

func TestLaMismaClaveNoDuplicaLaFactura(t *testing.T) {
	api := client(t)
	key := unique("prueba")
	first, err := api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 100}, facturear.WithIdempotencyKey(key))
	check(t, err)
	second, err := api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 100}, facturear.WithIdempotencyKey(key))
	check(t, err)
	equal(t, second.BatchID, first.BatchID)
	equal(t, []any{first.Replayed, second.Replayed, second.IdempotencyKey}, []any{false, true, key})
	_, err = api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 200}, facturear.WithIdempotencyKey(key))
	equal(t, apiError(t, err, 422, "IDEMPOTENCY_KEY_REUSED").IdempotencyKey, key)
}

func TestReintentaSinDuplicar(t *testing.T) {
	api := client(t)
	// En drop, la primera vez se encoló y se cortó la conexión: el reintento recibe esa misma respuesta
	for scenario, replayed := range map[string]bool{"flaky": false, "rate": false, "drop": true} {
		queued, err := api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 1, Description: scenario})
		check(t, err)
		equal(t, queued.Replayed, replayed)
	}
}

func TestSinReintentosUnCorteAvisaConLaClave(t *testing.T) {
	api := client(t, facturear.WithMaxRetries(0))
	_, err := api.Webhooks.List(ctx) // deja una conexión abierta: net/http no tiene que reintentar por su cuenta
	check(t, err)
	key := unique("pedido")
	_, err = api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 1, Description: "drop"}, facturear.WithIdempotencyKey(key))
	var connErr *facturear.ConnectionError
	if !errors.As(err, &connErr) || connErr.Err == nil {
		t.Fatalf("got %v, want ConnectionError", err)
	}
	equal(t, connErr.IdempotencyKey, key)
}

func TestUnRechazoTraeElMotivo(t *testing.T) {
	key := unique("rechazo")
	_, err := client(t).Invoices.CreateAndWait(ctx, facturear.CreateInvoice{ImpTotal: 1, Description: "reject"}, poll, facturear.WithIdempotencyKey(key))
	var rejected *facturear.InvoiceRejectedError
	if !errors.As(err, &rejected) || !strings.HasPrefix(rejected.Messages[0], "10016") || rejected.BatchID == "" {
		t.Fatalf("got %v, want InvoiceRejectedError", err)
	}
	equal(t, rejected.IdempotencyKey, key)
	var base facturear.Error
	if !errors.As(err, &base) {
		t.Fatal("todos los errores cumplen facturear.Error")
	}
}

func TestSiElLoteNoTerminaAvisaCual(t *testing.T) {
	api := client(t)
	stuck := facturear.CreateInvoice{ImpTotal: 1, Description: "stuck"}
	key := unique("demora")
	_, err := api.Invoices.CreateAndWait(ctx, stuck, facturear.WithWait(30*time.Millisecond), poll, facturear.WithIdempotencyKey(key))
	var timeout *facturear.BatchTimeoutError
	if !errors.As(err, &timeout) || !strings.HasPrefix(timeout.BatchID, "bat_") {
		t.Fatalf("got %v, want BatchTimeoutError", err)
	}
	equal(t, timeout.IdempotencyKey, key)
	equal(t, strings.Contains(err.Error(), "no emitas la factura de nuevo: todavía puede salir autorizada"), true)

	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	_, err = api.Invoices.CreateAndWait(short, stuck, poll)
	if !errors.As(err, &timeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want BatchTimeoutError por el contexto", err)
	}
}

func TestLosErroresTraenCodigoYQueHacer(t *testing.T) {
	api := client(t)
	_, err := api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 1, Description: "plan"})
	plan := apiError(t, err, 403, "PLAN_REQUIRED")
	equal(t, plan.Body["upgradeUrl"], "https://www.facture.ar/app/planes")
	if plan.Resolution == "" {
		t.Fatal("falta resolution")
	}
	_, err = api.Invoices.Create(ctx, facturear.CreateInvoice{})
	equal(t, len(apiError(t, err, 400, "invalid_request").Details.([]any)), 1)
	_, err = client(t, facturear.WithAPIKey("mala")).Invoices.List(ctx, facturear.ListInvoicesParams{})
	apiError(t, err, 401, "unauthorized")
}

func TestLotes(t *testing.T) {
	api := client(t)
	queued, err := api.Invoices.CreateBatch(ctx, []facturear.CreateInvoice{{ImpTotal: 10}, {ImpTotal: 20, Description: "reject"}})
	check(t, err)
	_, err = api.Batches.Add(ctx, queued.BatchID, []facturear.CreateInvoice{{ImpTotal: 30}})
	check(t, err)
	batch, err := api.Batches.Wait(ctx, queued.BatchID, poll)
	check(t, err)
	equal(t, []any{batch.Status, batch.SuccessfulItems, batch.FailedItems}, []any{facturear.BatchCompletedWithErrors, 2, 1})
	for _, item := range batch.Items {
		if item.Status == facturear.BatchItemError {
			retried, err := api.Batches.RetryItem(ctx, batch.ID, item.ID)
			check(t, err)
			equal(t, retried.NewStatus, facturear.BatchItemPending)
		}
	}
	batch, err = api.Batches.Wait(ctx, batch.ID, poll)
	check(t, err)
	equal(t, batch.Status, facturear.BatchCompleted)
	page, err := api.Batches.List(ctx, facturear.ListBatchesParams{Limit: 1})
	check(t, err)
	equal(t, len(page.Batches), 1)
}

func TestListarPDFXMLMailYAnular(t *testing.T) {
	api := client(t)
	invoice, err := api.Invoices.CreateAndWait(ctx, facturear.CreateInvoice{ImpTotal: 500, ClientName: "Ana Ñandú"}, poll)
	check(t, err)
	page, err := api.Invoices.List(ctx, facturear.ListInvoicesParams{Receptor: "Ñandú", Limit: 5, Status: facturear.InvoiceSuccess})
	check(t, err)
	equal(t, page.Invoices[0].ID, invoice.ID)
	equal(t, page.Pagination.Limit, 5)
	pdf, err := api.Invoices.PDF(ctx, invoice.ID)
	check(t, err)
	equal(t, bytes.HasPrefix(pdf, []byte("%PDF-")), true)
	xml, err := api.Invoices.XML(ctx, invoice.ID)
	check(t, err)
	equal(t, strings.Contains(xml, "FECAESolicitarResponse"), true)
	sent, err := api.Invoices.Email(ctx, invoice.ID, facturear.EmailParams{To: []string{"ana@example.com"}})
	check(t, err)
	equal(t, sent.To, []string{"ana@example.com"})
	note, err := api.Invoices.VoidAndWait(ctx, invoice.ID, poll)
	check(t, err)
	equal(t, note.InvoiceType, facturear.InvoiceTypeNotaCreditoC)
	_, err = api.Invoices.Void(ctx, invoice.ID)
	if apiError(t, err, 409, "conflict").Body["creditNoteId"] == nil {
		t.Fatal("falta creditNoteId")
	}
}

func TestAdministrarWebhooks(t *testing.T) {
	hook := facturear.CreateWebhook{URL: "https://example.com/facturear", Events: []facturear.WebhookEvent{facturear.EventInvoiceCompleted}}
	_, err := client(t).Webhooks.Create(ctx, hook)
	apiError(t, err, 403, "TEST_KEY_READ_ONLY")
	production := client(t, facturear.WithAPIKey("prod_sk_mock"))
	created, err := production.Webhooks.Create(ctx, hook)
	check(t, err)
	equal(t, created.Secret, "whsec_mock")
	off := false
	updated, err := production.Webhooks.Update(ctx, created.ID, facturear.UpdateWebhook{IsActive: &off})
	check(t, err)
	equal(t, []any{updated.IsActive, updated.URL}, []any{false, hook.URL})
	hooks, err := production.Webhooks.List(ctx)
	check(t, err)
	found := false
	for _, item := range hooks {
		found = found || item.ID == created.ID
	}
	equal(t, found, true)
	check(t, production.Webhooks.Delete(ctx, created.ID))
}

func TestVerificarLaFirma(t *testing.T) {
	const body = `{"id":"evt_1","event":"invoice.completed","nota":"ñ"}`
	const signature = "t=1700000000,v1=2f31fa4796029b784fe9935a545ef51042e48ecc01c8635cd97ccb195532bbfa"
	at := func(seconds int64) facturear.VerifyOption { return facturear.WithNow(time.Unix(seconds, 0)) }
	event, err := facturear.VerifyWebhook(body, signature, "whsec_test", at(1700000100))
	check(t, err)
	equal(t, []string{event.ID, string(event.Raw)}, []string{"evt_1", body})
	_, err = facturear.VerifyWebhook([]byte(body), "v1=00, "+signature, "whsec_test", at(1700000300))
	check(t, err)
	_, err = facturear.VerifyWebhook(body, signature, "whsec_test", facturear.WithTolerance(0))
	check(t, err)

	rejected := func(body, signature, secret string, now int64) {
		t.Helper()
		_, err := facturear.VerifyWebhook(body, signature, secret, at(now))
		var signatureErr *facturear.WebhookSignatureError
		if !errors.As(err, &signatureErr) {
			t.Fatalf("got %v, want WebhookSignatureError", err)
		}
	}
	rejected(body+" ", signature, "whsec_test", 1700000100)
	rejected(body, signature, "whsec_otro", 1700000100)
	rejected(body, signature, "", 1700000100)
	rejected(body, signature, "whsec_test", 1700000301)
	rejected(body, signature, "whsec_test", 1699999699)
	for _, bad := range []string{"", "t=1700000000", "v1=00", "t=x,v1=zz"} {
		rejected(body, bad, "whsec_test", 1700000100)
	}
}

func TestLaFacturaCompletaUsaLosNombresDeLaAPI(t *testing.T) {
	same := true
	full := facturear.CreateInvoice{
		ImpTotal: 12100.55, Cuit: "20111111112", CuitID: "c1", Description: "Servicio", DocTipo: facturear.DocTypeCUIT, DocNro: 30712345678,
		CondicionIVAReceptorID: 1, ClientName: "ACME", ClientAddress: "Calle 1", CondicionVenta: facturear.CondicionVentaContado, EmailTo: []string{"a@example.com"},
		InvoiceType: facturear.InvoiceTypeFacturaA, PtoVta: 3, Concepto: 2, CbteFch: "20261228", FchServDesde: "20261201", FchServHasta: "20261231",
		FchVtoPago: "20270110", MonID: "DOL", MonCotiz: 1450.5, ImpNeto: 10000.45, ImpIVA: 2100.1, ImpTrib: 0.1, ImpTotConc: 0.2, ImpOpEx: 0.3,
		Export:     &facturear.ExportData{Kind: 2, Country: 212, CountryCuit: 55000002126, ClientAddress: "1 Main St", PaidInSameCurrency: &same},
		Iva:        []facturear.Iva{{ID: facturear.IvaRate21, BaseImp: 10000.45, Importe: 2100.1}},
		Tributos:   []facturear.Tributo{{ID: 2, Desc: "IIBB", BaseImp: 1, Alic: 3, Importe: 0.1}},
		Opcionales: []facturear.Opcional{{ID: "2101", Valor: "x"}}, Compradores: []facturear.Comprador{{DocTipo: facturear.DocTypeDNI, DocNro: 30111222, Porcentaje: 100}},
		PeriodoAsoc: &facturear.PeriodoAsoc{FchDesde: "20261201", FchHasta: "20261231"}, Actividades: []facturear.Actividad{{ID: 620100}},
		Items:     []facturear.InvoiceLine{{Description: "Hora", Quantity: 1, UnitPrice: 10000.45, Subtotal: 10000.45}},
		CbtesAsoc: []facturear.CbteAsoc{{Tipo: facturear.InvoiceTypeFacturaA, PtoVta: 3, Nro: 12}},
	}
	// El mock rechaza los campos que no están en la API
	queued, err := client(t).Invoices.Create(ctx, full)
	check(t, err)
	batch, err := client(t).Batches.Get(ctx, queued.BatchID)
	check(t, err)
	var sent map[string]any
	check(t, json.Unmarshal(batch.Items[0].RequestBody, &sent))
	equal(t, len(sent), reflect.TypeOf(full).NumField())
	equal(t, []any{sent["impTotal"], sent["docNro"]}, []any{12100.55, 30712345678.0})
	line := sent["items"].([]any)[0].(map[string]any)
	equal(t, []any{line["discount"], line["ivaRate"]}, []any{0.0, 0.0})

	minimal, err := json.Marshal(facturear.CreateInvoice{ImpTotal: 15000})
	check(t, err)
	equal(t, string(minimal), `{"impTotal":15000}`)
	cleared, err := json.Marshal(facturear.UpdateWebhook{Headers: map[string]string{}})
	check(t, err)
	equal(t, string(cleared), `{"headers":null}`)
}

type handler = func(http.ResponseWriter, *http.Request)

// answers arma un servidor que da estas respuestas en orden (la última se repite) y anota los pedidos.
func answers(t *testing.T, replies ...handler) (*facturear.Client, func() []*http.Request) {
	t.Helper()
	var lock sync.Mutex
	var requests []*http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // sin esto, el servidor no se entera de que el cliente cortó
		lock.Lock()
		requests = append(requests, r)
		reply := replies[min(len(requests), len(replies))-1]
		lock.Unlock()
		reply(w, r)
	}))
	t.Cleanup(server.Close)
	api := client(t, facturear.WithBaseURL(server.URL+"/"), facturear.WithTimeout(300*time.Millisecond), facturear.WithMaxRetries(1))
	return api, func() []*http.Request {
		lock.Lock()
		defer lock.Unlock()
		return requests
	}
}

// cut corta la conexión sin contestar.
func cut(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

func reply(status int, body string, headers ...string) handler {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestCuandoReintenta(t *testing.T) {
	ok := reply(200, `{"batchId":"bat_1","sent":true}`)
	create := func(api *facturear.Client) error {
		_, err := api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 1})
		return err
	}
	email := func(api *facturear.Client) error {
		_, err := api.Invoices.Email(ctx, "a/b", facturear.EmailParams{To: []string{"a@example.com"}})
		return err
	}
	hang := func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	for name, test := range map[string]struct {
		call  func(*facturear.Client) error
		first handler
		calls int
	}{
		"409 en curso":               {create, reply(409, `{"code":"IDEMPOTENCY_KEY_IN_PROGRESS"}`), 2},
		"409 común":                  {create, reply(409, `{"code":"conflict"}`), 1},
		"429 sin Retry-After":        {create, reply(429, `{}`), 1},
		"429 en un POST sin clave":   {email, reply(429, `{}`, "Retry-After", "0"), 2},
		"5xx en un POST sin clave":   {email, reply(502, `<html>`), 1},
		"5xx con clave":              {create, reply(502, `<html>`), 2},
		"sin respuesta en el tiempo": {create, hang, 2},
		"otro código con esa clave":  {create, reply(400, `{"code":"IDEMPOTENCY_KEY_IN_PROGRESS"}`), 1},
	} {
		t.Run(name, func(t *testing.T) {
			api, requests := answers(t, test.first, ok)
			err := test.call(api)
			equal(t, len(requests()), test.calls)
			for _, r := range requests() {
				equal(t, r.Header.Get("Idempotency-Key"), requests()[0].Header.Get("Idempotency-Key"))
			}
			equal(t, err == nil, test.calls == 2)
		})
	}
}

func TestSiFallaElSeguimientoElErrorTraeLaClave(t *testing.T) {
	queued := reply(200, `{"batchId":"bat_1"}`)
	issue := func(api *facturear.Client, options ...facturear.CallOption) error {
		_, err := api.Invoices.CreateAndWait(ctx, facturear.CreateInvoice{ImpTotal: 1}, options...)
		return err
	}
	void := func(api *facturear.Client, options ...facturear.CallOption) error {
		_, err := api.Invoices.VoidAndWait(ctx, "inv_1", options...)
		return err
	}
	keyOf := func(err error) string {
		var apiErr *facturear.APIError
		var connErr *facturear.ConnectionError
		switch {
		case errors.As(err, &apiErr):
			return apiErr.IdempotencyKey
		case errors.As(err, &connErr):
			return connErr.IdempotencyKey
		}
		t.Fatalf("got %v", err)
		return ""
	}
	done := reply(200, `{"id":"bat_1","status":"completed","items":[{"status":"completed","responseBody":{"invoiceId":"inv_2"}}]}`)
	empty := reply(200, `{"id":"bat_1","status":"completed","items":[]}`)
	for name, replies := range map[string][]handler{
		"corte": {queued, cut}, "5xx": {queued, reply(500, ``)}, "sin JSON": {queued, reply(200, `<html>`)}, "404": {queued, reply(404, `{}`)},
		"lote vacío": {queued, empty}, "falla al traer la factura": {queued, done, reply(404, `{}`)},
	} {
		t.Run(name, func(t *testing.T) {
			for _, call := range []func(*facturear.Client, ...facturear.CallOption) error{issue, void} {
				api, _ := answers(t, replies...)
				equal(t, keyOf(call(api, facturear.WithIdempotencyKey("pedido-7"))), "pedido-7")
				api, requests := answers(t, replies...)
				generated := keyOf(call(api))
				equal(t, generated, requests()[0].Header.Get("Idempotency-Key"))
				equal(t, len(generated), 36)
			}
		})
	}
}

func TestUnaClaveInvalidaNoSeManda(t *testing.T) {
	api, requests := answers(t, reply(200, `{"batchId":"bat_1"}`))
	for _, key := range []string{"", "ñ", "a\nb", "a\x7f", strings.Repeat("x", 256)} {
		option := facturear.WithIdempotencyKey(key)
		_, create := api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 1}, option)
		_, add := api.Batches.Add(ctx, "bat_1", nil, option)
		_, void := api.Invoices.VoidAndWait(ctx, "inv_1", option)
		_, do := api.Do(ctx, http.MethodPost, "/api/invoices", facturear.Request{}, option)
		for _, err := range []error{create, add, void, do} {
			var configErr *facturear.ConfigError
			equal(t, errors.As(err, &configErr), true)
		}
	}
	equal(t, len(requests()), 0)
	_, err := api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 1}, facturear.WithIdempotencyKey(strings.Repeat("~", 255)))
	check(t, err)
}

func TestRespuestasRaras(t *testing.T) {
	for _, body := range []string{`<html>`, ``, `null`, `[]`, `{}`} {
		api, requests := answers(t, reply(200, body))
		_, err := api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 1}, facturear.WithIdempotencyKey("k"))
		equal(t, apiError(t, err, 200, "http_200").IdempotencyKey, "k")
		equal(t, len(requests()), 1)
		_, err = api.Batches.Wait(ctx, "bat_1")
		apiError(t, err, 200, "http_200")
	}

	api, requests := answers(t, reply(302, ``, "Location", "/otro"))
	_, err := api.Invoices.List(ctx, facturear.ListInvoicesParams{})
	apiError(t, err, 302, "http_302")
	_, err = api.Invoices.Create(ctx, facturear.CreateInvoice{ImpTotal: 1}, facturear.WithIdempotencyKey("k"))
	equal(t, apiError(t, err, 302, "http_302").IdempotencyKey, "k")
	equal(t, len(requests()), 2)

	api, _ = answers(t, reply(400, `<html>`))
	_, err = api.Invoices.Get(ctx, "x")
	equal(t, apiError(t, err, 400, "http_400").Message, "HTTP 400")

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = api.Invoices.Create(cancelled, facturear.CreateInvoice{ImpTotal: 1})
	equal(t, errors.Is(err, context.Canceled), true)
}

func TestMensajesDeUnItem(t *testing.T) {
	for body, want := range map[string][]string{
		`{"errorMessages":["a",{"code":1}]}`:    {"a", `{"code":1}`},
		`{"errorMessages":"a"}`:                 {"a"},
		`{"errorMessages":null,"error":"b"}`:    {"b"},
		`{"errorMessages":[],"error":"b"}`:      {"b"},
		`{"success":false}`:                     nil,
		`null`:                                  nil,
		`"texto"`:                               nil,
		`{"error":{"code":"x"},"otro":[1,2,3]}`: {`{"code":"x"}`},
	} {
		equal(t, facturear.ErrorMessagesOf(facturear.BatchItem{ResponseBody: json.RawMessage(body)}), want)
	}
}

func TestLaClaveNoSeImprime(t *testing.T) {
	api := client(t, facturear.WithAPIKey(" test_sk_secreta\n"), facturear.WithBaseURL("http://127.0.0.1:1"), facturear.WithMaxRetries(0))
	_, noResponse := api.Invoices.Get(ctx, "x")
	_, invalid := facturear.New(facturear.WithAPIKey("test_sk_se\ncreta"))
	_, accent := facturear.New(facturear.WithAPIKey("test_sk_ñcreta"))
	for _, value := range []any{*api, api, noResponse, errors.Unwrap(noResponse), invalid, accent} {
		for _, format := range []string{"%v", "%+v", "%#v", "%s", "%d", "%x"} {
			out := fmt.Sprintf(format, value)
			if value == nil || strings.Contains(out, "creta") || strings.Contains(out, fmt.Sprintf("%x", "creta")) {
				t.Fatalf("%s imprime la clave: %s", format, out)
			}
		}
	}

	_, err := client(t, facturear.WithAPIKey(" test_sk_mock\n")).Webhooks.List(ctx)
	check(t, err)

	t.Setenv("FACTUREAR_API_KEY", " ")
	for _, options := range [][]facturear.Option{nil, {facturear.WithAPIKey("")}} {
		if _, err := facturear.New(options...); err == nil || !strings.Contains(err.Error(), "https://www.facture.ar/app/api-keys") {
			t.Fatalf("got %v", err)
		}
	}
	t.Setenv("FACTUREAR_API_KEY", "test_sk_mock\n")
	_, err = facturear.New()
	check(t, err)
}
