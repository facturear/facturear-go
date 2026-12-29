// Package facturear es el SDK de facture.ar para Go. Emite facturas electrónicas de ARCA (ex AFIP) con CAE.
//
//	api, err := facturear.New() // lee FACTUREAR_API_KEY
//	factura, err := api.Invoices.CreateAndWait(ctx, facturear.CreateInvoice{ImpTotal: 15000})
//
// Más en https://www.facture.ar/developers.
package facturear

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Version es la versión del SDK.
const Version = "0.1.0"

const maxRetryAfter = 60 * time.Second

// Client es el cliente de la API de facture.ar. La clave define el entorno: test_sk_ prueba,
// prod_sk_ emite de verdad. Se puede usar desde varias goroutines.
type Client struct {
	Invoices *InvoicesService
	Batches  *BatchesService
	Webhooks *WebhooksService

	apiKey     func() string // una función, para que fmt nunca pueda imprimir la clave
	baseURL    string
	host       string
	timeout    time.Duration
	maxRetries int
	http       *http.Client
}

type config struct {
	apiKey     *string
	baseURL    string
	timeout    time.Duration
	maxRetries int
	http       *http.Client
}

// Option configura el cliente en [New].
type Option func(*config)

// WithAPIKey usa esta clave en lugar de la variable de entorno FACTUREAR_API_KEY.
func WithAPIKey(key string) Option { return func(c *config) { c.apiKey = &key } }

// WithBaseURL cambia la dirección de la API. Por defecto, https://www.facture.ar.
func WithBaseURL(baseURL string) Option { return func(c *config) { c.baseURL = baseURL } }

// WithTimeout es el tiempo máximo de cada pedido. Por defecto, 30 segundos.
func WithTimeout(d time.Duration) Option { return func(c *config) { c.timeout = d } }

// WithMaxRetries es la cantidad de reintentos ante cortes, 5xx y 429. Por defecto, 3.
func WithMaxRetries(n int) Option { return func(c *config) { c.maxRetries = n } }

// WithHTTPClient usa otro http.Client, por ejemplo con un proxy. El SDK no sigue redirecciones.
func WithHTTPClient(h *http.Client) Option { return func(c *config) { c.http = h } }

// New crea el cliente. Sin [WithAPIKey], lee la clave de FACTUREAR_API_KEY.
func New(options ...Option) (*Client, error) {
	cfg := config{baseURL: "https://www.facture.ar", timeout: 30 * time.Second, maxRetries: 3, http: &http.Client{}}
	for _, option := range options {
		option(&cfg)
	}
	key := os.Getenv("FACTUREAR_API_KEY")
	if cfg.apiKey != nil {
		key = *cfg.apiKey
	}
	if key = strings.TrimSpace(key); key == "" {
		return nil, &ConfigError{"falta la API key. Creala en https://www.facture.ar/app/api-keys y pasala con WithAPIKey o en FACTUREAR_API_KEY"}
	}
	if !printable(key) {
		return nil, &ConfigError{"la API key tiene caracteres inválidos. Copiala de nuevo desde https://www.facture.ar/app/api-keys"}
	}
	base, err := url.Parse(cfg.baseURL)
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") {
		return nil, &ConfigError{fmt.Sprintf("la URL base %q no es válida", cfg.baseURL)}
	}
	httpClient := *cfg.http
	// Seguir una redirección mandaría la clave a otro host
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	c := &Client{
		apiKey:     func() string { return key },
		baseURL:    strings.TrimRight(cfg.baseURL, "/"),
		host:       base.Host,
		timeout:    cfg.timeout,
		maxRetries: cfg.maxRetries,
		http:       &httpClient,
	}
	c.Invoices = &InvoicesService{c}
	c.Batches = &BatchesService{c}
	c.Webhooks = &WebhooksService{c}
	return c, nil
}

// Request son los datos opcionales de un pedido hecho con [Client.Do].
type Request struct {
	Query url.Values
	// Body se manda como JSON. Con nil no se manda cuerpo.
	Body any
	// Accept es, por defecto, application/json.
	Accept string
}

// Response es una respuesta 2xx de la API.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Do hace un pedido a la API, con reintentos. Sirve para operaciones que el SDK todavía no cubre.
// Un POST sin [WithIdempotencyKey] no se reintenta ante un corte o un 5xx.
func (c *Client) Do(ctx context.Context, method, path string, r Request, options ...CallOption) (*Response, error) {
	key := ""
	if given := newCallConfig(options).idempotencyKey; given != nil {
		if key = *given; key == "" || len(key) > 255 || !printable(key) {
			return nil, &ConfigError{"la Idempotency-Key tiene que tener entre 1 y 255 caracteres ASCII imprimibles"}
		}
	}
	target := c.baseURL + path
	if len(r.Query) > 0 {
		target += "?" + r.Query.Encode()
	}
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = json.Marshal(r.Body); err != nil {
			return nil, &ConfigError{"no se pudo convertir el pedido a JSON: " + err.Error()}
		}
	}
	// Un POST sin clave podría repetir la operación: ese no se reintenta ante un corte o un 5xx
	repeatable := !strings.EqualFold(method, http.MethodPost) || key != ""

	for attempt := 0; ; attempt++ {
		last := attempt >= c.maxRetries
		wait := backoff(attempt)
		res, err := c.send(ctx, method, target, body, r.Accept, key)
		if err != nil {
			if last || !repeatable || ctx.Err() != nil {
				return nil, &ConnectionError{Host: c.host, IdempotencyKey: key, Err: err}
			}
		} else {
			if res.Status >= 200 && res.Status < 300 {
				return res, nil
			}
			apiErr := newAPIError(res, key)
			retryAfter := res.Header.Get("Retry-After")
			retry := res.Status == http.StatusTooManyRequests && retryAfter != "" ||
				res.Status == http.StatusConflict && apiErr.Code == "IDEMPOTENCY_KEY_IN_PROGRESS" ||
				res.Status >= 500 && repeatable
			if last || !retry {
				return nil, apiErr
			}
			if seconds, err := strconv.ParseFloat(retryAfter, 64); err == nil && seconds >= 0 {
				wait = time.Duration(math.Min(seconds, maxRetryAfter.Seconds()) * float64(time.Second))
			}
		}
		if err := sleep(ctx, wait); err != nil {
			return nil, &ConnectionError{Host: c.host, IdempotencyKey: key, Err: err}
		}
	}
}

func (c *Client) send(ctx context.Context, method, target string, body []byte, accept, key string) (*Response, error) {
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", c.apiKey())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "facturear-go/"+Version)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		// En minúsculas a propósito: con "Idempotency-Key", net/http reintenta por su cuenta y no respeta WithMaxRetries
		req.Header["idempotency-key"] = []string{key}
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	return &Response{Status: res.StatusCode, Header: res.Header, Body: data}, nil
}

// json hace el pedido y lee la respuesta en out.
func (c *Client) json(ctx context.Context, method, path string, r Request, out any, options ...CallOption) (*Response, error) {
	res, err := c.Do(ctx, method, path, r, options...)
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal(res.Body, out)
	// Un JSON que no es el esperado, por ejemplo null, deja la respuesta vacía sin dar error
	if answer, ok := out.(interface{ complete() bool }); err == nil && ok && !answer.complete() {
		err = errors.New("faltan datos")
	}
	if err != nil {
		return nil, unexpected(res.Status, "no se pudo leer la respuesta de la API: "+err.Error())
	}
	return res, nil
}

func (c *Client) queue(ctx context.Context, method, path string, body any, options []CallOption) (*Queued, error) {
	key := newCallConfig(options).idempotencyKey
	if key == nil {
		uuid, err := newUUID()
		if err != nil {
			return nil, &ConfigError{"no se pudo generar la Idempotency-Key: " + err.Error()}
		}
		key = &uuid
	}
	var queued Queued
	res, err := c.json(ctx, method, path, Request{Body: body}, &queued, WithIdempotencyKey(*key))
	if err != nil {
		return nil, withKey(err, *key)
	}
	queued.IdempotencyKey = *key
	queued.Replayed = res.Header.Get("Idempotent-Replayed") == "true"
	return &queued, nil
}

type callConfig struct {
	idempotencyKey *string // nil si no se pidió ninguna
	wait, poll     time.Duration
}

// CallOption ajusta un pedido puntual.
type CallOption func(*callConfig)

// WithIdempotencyKey usa esta clave al emitir, agregar o anular: una por factura, de 1 a 255
// caracteres ASCII imprimibles. Sin esta opción, el SDK genera un UUID.
func WithIdempotencyKey(key string) CallOption {
	return func(c *callConfig) { c.idempotencyKey = &key }
}

// WithWait es cuánto esperar a que termine el lote, en los métodos que esperan. Por defecto, 60 segundos.
func WithWait(d time.Duration) CallOption { return func(c *callConfig) { c.wait = d } }

// WithPoll es cada cuánto consultar el lote, en los métodos que esperan. Por defecto, 1 segundo.
func WithPoll(d time.Duration) CallOption { return func(c *callConfig) { c.poll = d } }

func newCallConfig(options []CallOption) callConfig {
	cfg := callConfig{wait: 60 * time.Second, poll: time.Second}
	for _, option := range options {
		option(&cfg)
	}
	return cfg
}

func printable(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < ' ' || r > '~' }) < 0
}

func backoff(attempt int) time.Duration {
	seconds := math.Min(0.5*math.Pow(2, float64(attempt)), 8) * (0.75 + rand.Float64()/2)
	return time.Duration(seconds * float64(time.Second))
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := crand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}
