# chaos-iol

Motor determinístico de *stress testing* financiero y generación de coberturas mínimas en Go, pensado para correr como CLI o servidor MCP junto al MCP oficial de InvertirOnline (IOL).

> **Aviso:** no es asesoramiento financiero. Las betas, shocks y puntajes de liquidez son supuestos calibrados, no predicciones. No se modelan comisiones, impuestos ni spreads.

## Qué hace

* **Stress test macro:** evalúa una cartera frente a 6 escenarios calibrados de Argentina y EE. UU. (salto del CCL, *carry trap*, caída tech, riesgo país, estanflación global y caída de petróleo/commodities).
* **Detección de falsa diversificación:** calcula concentración por ticker (`HHI_ticker`), por factor de riesgo (`HHI_factor`) e índice de falsa diversificación (`FDI`).
* **Antídoto mínimo con Side-Effect Guard:** propone el trade más chico (`CASH_INJECTION` o `ZERO_CASH_SWAP`) que mejora el peor escenario sin degradar el resto por debajo del piso de seguridad.
* **Cero ejecución de órdenes:** toda la matemática corre en Go determinístico (el LLM nunca calcula) y `chaos-iol` no tiene credenciales ni herramientas para operar. Cualquier orden se confirma con el usuario y se ejecuta desde el MCP oficial de IOL.

---

## Inicio rápido

Requiere **Go 1.25+**.

```bash
git clone [https://github.com/tizianno/chaos-iol.git](https://github.com/tizianno/chaos-iol.git)
cd chaos-iol
make build   # genera bin/chaos-iol
make test    # corre go test -race ./...
```

### 1. Probarlo en la terminal (sin IA ni cuenta de IOL)

Corre un diagnóstico completo sobre el portafolio sintético `tech-heavy` (6 CEDEARs tecnológicos + US$ 500 en efectivo):

```bash
./bin/chaos-iol attack --fixture tech-heavy
./bin/chaos-iol scenarios
```

### 2. Correrlo como MCP local (`stdio`) — recomendado para carteras reales

El binario corre localmente, sin exponer puertos ni enviar datos por red. Registrá `bin/chaos-iol` en tu cliente MCP (Claude Desktop, Kiro, OpenCode, etc.):

```json
{
  "mcpServers": {
    "chaos-iol": {
      "command": "/ruta/absoluta/a/chaos-iol/bin/chaos-iol",
      "args": ["serve"]
    }
  }
}
```

Luego, en un chat nuevo:

* **Sin cuenta de IOL:** pegá el contenido de [`examples/tech-heavy.json`](examples/tech-heavy.json) y pedile al asistente:
  > *"Usá chaos-iol para analizar qué tan diversificado está este portafolio y qué debería hacer para cubrirme."*
* **Con cuenta real de IOL:** conectá además el MCP oficial de IOL (`https://mcp.invertironline.com`, en modo *Solo lectura* o *Confirmar operaciones*) y pedí lo mismo sin pegar ningún JSON; el asistente leerá tu cartera directamente desde IOL.

El reporte HTML se guarda en `/tmp/chaos-iol/` (configurable con `--report-dir`) y se abre directo en el navegador.

### 3. Desplegarlo remoto por HTTP (Docker / claude.ai)

`claude.ai` requiere una URL pública con HTTPS (Streamable HTTP). Generá tu propio token de al menos 32 caracteres y levantá el contenedor:

```bash
export CHAOS_HTTP_TOKEN=$(openssl rand -hex 32)
docker build -t chaos-iol .
docker run --rm -p 8080:8080 \
  -e PORT=8080 \
  -e CHAOS_HTTP_TOKEN="$CHAOS_HTTP_TOKEN" \
  chaos-iol
```

En **claude.ai** (*Customize → Connectors → Add custom connector*):
1. **URL:** `https://<tu-dominio>/mcp`
2. **Authentication:** *No sign-in* y agregá el header `Authorization: Bearer <CHAOS_HTTP_TOKEN>`.
3. En un chat nuevo, activá el conector desde el botón **+** y corré el prompt de arriba.

Para entornos públicos sin secretos por usuario, se recomienda autenticar con OAuth 2.1 o desplegar detrás de un reverse proxy con *rate limiting*. El servidor expone `GET /healthz` para *health checks*.

---

## Resultado esperado (`examples/tech-heavy.json`)

| Herramienta | Resultado |
| :--- | :--- |
| `run_chaos_attack` | Peor escenario: caída tech EE. UU., **−22,65 % (−US$ 2.265,03)**. Alerta `FALSE_DIVERSIFICATION_DETECTED` |
| `find_antidote` (`CASH_INJECTION`) | #1: comprar **GLD** por US$ 14.292,98 → lleva el peor escenario a **−8,00 %** (siguen `XLE` y `KO`) |
| `find_antidote` (`ZERO_CASH_SWAP`) | #1: vender **5 NVDA** (US$ 200 c/u) y comprar **GLD** → parcial, mejora a **−19,59 %** |
| `generate_chaos_report` | Reporte HTML/SVG autocontenido (sin JavaScript) |

---

## Referencia MCP y entrada

| Herramienta | Propósito |
| :--- | :--- |
| `list_chaos_scenarios` | Lista los 6 escenarios macro y sus shocks |
| `run_chaos_attack` | Ejecuta el stress test, atribución de pérdidas y diagnóstico SPOF/FDI |
| `find_antidote` | Calcula hasta 3 propuestas de cobertura (`CASH_INJECTION` / `ZERO_CASH_SWAP`) filtradas por el Guard |
| `generate_chaos_report` | Recalcula todo en Go y genera el reporte HTML/SVG |

Formato mínimo de cartera:

```json
{
  "positions": [
    {"symbol": "SPY", "quantity": "10", "market_value": "5000.00", "currency": "USD"}
  ],
  "cash_ars": "0",
  "cash_usd": "1000.00",
  "fx_rate_ccl": "1762.00"
}
```

* Montos, cantidades, precios y `fx_rate_ccl` van como **strings decimales** (`shopspring/decimal`).
* Ratios, betas y shocks son **fracciones** (`-0.08` equivale a −8 %).
* En `quotes`, `price` es siempre el precio **por unidad** (en bonos/LECAPs cotizados cada 100 nominales, dividir por 100 antes de pasarlo).

---

## Configuración

Los flags de línea de comandos tienen prioridad sobre las variables de entorno.

| Flag | Variable de entorno | Por defecto | Descripción |
| :--- | :--- | :--- | :--- |
| `--timeout` | `CHAOS_TIMEOUT` | `5s` | Límite de tiempo por corrida |
| `--workers` | — | núcleos CPU | Workers paralelos por escenario |
| `--report-dir` | `CHAOS_REPORT_DIR` | `<tmp>/chaos-iol` | Directorio confinado (`os.Root`) para reportes HTML |
| `--log-level` | `CHAOS_LOG_LEVEL` | `info` | `debug`, `info`, `warn` o `error` (siempre en `stderr`) |
| `--http` | `PORT` | vacío (`stdio`) | Dirección HTTP (`:8080`, `127.0.0.1:8080`) |
| — | `CHAOS_HTTP_TOKEN` | — | Bearer token (≥ 32 caracteres). Obligatorio con `--http` |
| `--http-no-auth` | — | `false` | Desactiva el token en HTTP (solo pruebas locales) |

**Códigos de salida:** `0` éxito · `1` error de ejecución · `2` uso o entrada inválida.

---

## Garantías de seguridad

* **Sin credenciales ni ejecución:** `chaos-iol` solo lee payloads de entrada y propone operaciones; nunca toca cuentas de IOL.
* **Sin red saliente:** el binario corre completamente offline y no realiza llamadas externas.
* **Privacidad en logs:** el logger estructurado escribe en `stderr` y nunca registra tickers, cantidades ni saldos.
* **Fail-closed:** ante campos desconocidos, decimales fuera de rango o sin cobertura viable, falla con errores tipados sin inventar resultados.

---

## Límites conocidos y próximos pasos

* **Catálogo curado (35 instrumentos):** activos fuera del catálogo pasan por heurísticas (LECAPs, sufijos `D`/`C`, FCI) o caen en `UNKNOWN` con advertencia (si superan el 20 % invertido, el aviso sube al inicio). Las opciones no están modeladas por su comportamiento no lineal. Algunas especies dólar con ticker distinto al subyacente (como `GOGLD` vs. `GOOGL`) requieren sumarse manualmente al catálogo.
* **Una operación por propuesta y tope de swap:** cada recomendación usa un solo activo origen (máximo 50 % de una posición en `ZERO_CASH_SWAP`); sin cotizaciones devuelve `quantity_requires_quote: true`. En carteras muy concentradas en tech, cubrir hasta −8 % con `CASH_INJECTION` puede exigir capital alto (usar `ZERO_CASH_SWAP` acota el monto).
* **Moneda base USD:** los totales se reportan en USD y ARS, pero el ranking y el objetivo `tau` se evalúan en USD.
* **Roadmap:** autenticación OAuth 2.1 para despliegue remoto multiusuario, cobertura completa del panel de IOL y reportes HTML multilenguaje (ES/EN/PT). El detalle está en [`docs/roadmap.md`](docs/roadmap.md).