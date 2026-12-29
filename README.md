# facturear-go

SDK de [facture.ar](https://www.facture.ar) para Go. Emite facturas electrónicas de ARCA (ex AFIP) con CAE: A, B, C, E y M, con sus notas de crédito y débito.

- Sin certificados ni WSAA en tu código: el CUIT se configura una vez en facture.ar.
- No duplica facturas: cada pedido lleva una `Idempotency-Key` y los reintentos usan la misma.
- Tipos completos y ninguna dependencia.
- Las pruebas en homologación son gratis y no tienen límite.

*In English: [below](#in-english).*

## Instalación

Necesita Go 1.21 o más nuevo.

```bash
go get github.com/facturear/facturear-go@v0.1.0
```

Creá una API key en [facture.ar/app/api-keys](https://www.facture.ar/app/api-keys) y guardala en `FACTUREAR_API_KEY`. La clave define el entorno: con `test_sk_` las facturas son de prueba, sin valor fiscal; con `prod_sk_` son comprobantes reales. Emitir en producción por API necesita un [plan pago](https://www.facture.ar/precios).

## Emitir una factura

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/facturear/facturear-go"
)

func main() {
	api, err := facturear.New() // lee FACTUREAR_API_KEY
	if err != nil {
		log.Fatal(err)
	}

	factura, err := api.Invoices.CreateAndWait(context.Background(), facturear.CreateInvoice{
		ImpTotal:    15000,
		Description: "Clase de guitarra",
	})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(factura.VoucherNumber, facturear.CAEOf(factura).Code)
}
```

Solo `ImpTotal` es obligatorio: el tipo de comprobante, el punto de venta y el concepto salen de la configuración de tu CUIT. Los campos tienen los nombres de ARCA y están todos en la [referencia de la API](https://docs.facture.ar/es/api-reference/index).

Una Factura B a un DNI, con el IVA discriminado y envío por mail:

```go
factura, err := api.Invoices.CreateAndWait(ctx, facturear.CreateInvoice{
	InvoiceType:            facturear.InvoiceTypeFacturaB,
	DocTipo:                facturear.DocTypeDNI,
	DocNro:                 30111222,
	CondicionIVAReceptorID: 5,
	ClientName:             "Juan Pérez",
	ImpNeto:                10000,
	ImpIVA:                 2100,
	ImpTotal:               12100,
	Iva:                    []facturear.Iva{{ID: facturear.IvaRate21, BaseImp: 10000, Importe: 2100}},
	EmailTo:                []string{"cliente@example.com"},
})
```

## Reintentar sin duplicar

El SDK reintenta solo los cortes, los `5xx` y los `429`, siempre con la misma clave. Si tu proceso se puede caer en el medio, usá una clave propia, por ejemplo el número de pedido, y repetí el mismo pedido con ella:

```go
api.Invoices.CreateAndWait(ctx, factura, facturear.WithIdempotencyKey("pedido-"+pedido.ID))
```

## Errores

Se distinguen con `errors.As`:

```go
var rechazada *facturear.InvoiceRejectedError
if errors.As(err, &rechazada) {
	fmt.Println(rechazada.Messages)
}
```

| Error | Qué pasó | Qué hacer |
| --- | --- | --- |
| `*InvoiceRejectedError` | ARCA la rechazó. El motivo está en `Messages` | Corregila y mandala con una clave nueva |
| `*BatchTimeoutError` | ARCA todavía no respondió | Seguí el lote con `api.Batches.Wait(ctx, e.BatchID)`. No la emitas de nuevo: puede salir autorizada |
| `*APIError` | La API no aceptó el pedido: `Status`, `Code`, `Message`, `Resolution` | Decidí según `Code` |
| `*ConnectionError` | No hubo respuesta | Reintentá con `e.IdempotencyKey` |

## Todo lo que hace

| Método | Para qué |
| --- | --- |
| `Invoices.Create`, `CreateAndWait`, `CreateBatch` | Emitir una factura o hasta 500 juntas |
| `Invoices.List`, `Get`, `PDF`, `XML` | Buscar facturas y bajar el PDF o la respuesta de ARCA |
| `Invoices.Email` | Mandar el PDF por mail |
| `Invoices.Void`, `VoidAndWait` | Anular con una nota de crédito por el total |
| `Batches.Get`, `List`, `Add`, `Wait`, `RetryItem` | Seguir y completar lotes |
| `Webhooks.List`, `Create`, `Update`, `Delete` | Administrar avisos (con clave de producción) |
| `VerifyWebhook` | Comprobar la firma de un aviso |

## Webhooks

`VerifyWebhook` necesita el cuerpo tal como llegó, antes de convertirlo de JSON:

```go
http.HandleFunc("/webhooks/facturear", func(w http.ResponseWriter, r *http.Request) {
	cuerpo, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "no se pudo leer", http.StatusBadRequest)
		return
	}
	aviso, err := facturear.VerifyWebhook(cuerpo, r.Header.Get("Facturear-Signature"), os.Getenv("FACTUREAR_WEBHOOK_SECRET"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if aviso.Event == facturear.EventInvoiceCompleted {
		log.Printf("%s", aviso.Raw)
	}
})
```

## In English

Go SDK for [facture.ar](https://www.facture.ar): issue Argentine electronic invoices (ARCA, formerly AFIP) and get the CAE, without handling WSAA certificates. Create a free test key at [facture.ar/app/api-keys](https://www.facture.ar/app/api-keys), set `FACTUREAR_API_KEY` and call `api.Invoices.CreateAndWait(ctx, facturear.CreateInvoice{ImpTotal: 15000})`. Retries reuse the same `Idempotency-Key`, so a network failure never issues the same invoice twice. Test keys run in ARCA homologation, free and without limits; production keys issue real vouchers.

## Más

- [Otros lenguajes](https://github.com/facturear)
- [Facturar desde Claude, ChatGPT o Cursor (MCP)](https://github.com/facturear/facturear-mcp)
- [Documentación](https://docs.facture.ar) y [OpenAPI](https://www.facture.ar/openapi.json)
- Ayuda: [facture.ar/soporte](https://www.facture.ar/soporte)

## Desarrollo

```bash
python3 testdata/mock_server.py &   # imita la API; no emite nada
go test ./...
```

Licencia MIT.
