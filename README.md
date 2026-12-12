# chaos-iol

Servidor MCP y CLI que somete un portafolio a escenarios macro de Argentina y EE.UU., detecta falsa diversificación y propone la operación más chica que mejora el peor escenario. Pensado para usarse junto al MCP oficial de InvertirOnline (IOL).

> No es asesoramiento de inversión. Betas y shocks son supuestos calibrados, no predicciones. No se modelan comisiones, impuestos ni spreads.

## Por qué existe

Varios tickers pueden parecer diversificados y depender todos del mismo factor (tecnología de EE.UU., dólar CCL, riesgo país). `chaos-iol` mide esa dependencia con seis escenarios de estrés y calcula una cobertura concreta, con su tabla *Antes vs. Después*.

Un asistente de IA lee el portafolio desde el MCP de IOL y se lo pasa a `chaos-iol`. Todos los números los calcula código Go determinista, no el modelo de lenguaje. **`chaos-iol` nunca opera**: no tiene credenciales ni código para enviar órdenes. Si el usuario confirma una propuesta, el asistente la ejecuta por el MCP de IOL.

## Instalación

Requiere Go 1.25 o más nuevo.

```
git clone https://github.com/tizianno/chaos-iol.git
cd chaos-iol
make build          # genera bin/chaos-iol
make test           # go test -race ./...
```

También hay un `Dockerfile` (binario estático, corre sin root) que escucha en el `PORT` de la plataforma.

## Uso

Se prueba con un **portafolio de ejemplo inventado**, sin datos reales y sin cuenta de IOL: seis acciones tecnológicas y US$ 500 en efectivo. Está en [`examples/tech-heavy.json`](examples/tech-heavy.json). El mensaje que se le pasa al asistente es siempre el mismo:

> Usá chaos-iol para ver qué tan diversificado está este portafolio y qué debería hacer para cubrirme.
>
> (y se pega debajo el contenido de `examples/tech-heavy.json`)

### Opción 1: local

1. Compilá: `make build`.
2. Conectá el binario a tu cliente MCP (Kiro, Claude Desktop, etc.):

   ```json
   { "mcpServers": { "chaos-iol": { "command": "/ruta/a/bin/chaos-iol", "args": ["serve"] } } }
   ```
3. En un chat nuevo, pegá el mensaje de arriba con el portafolio de ejemplo.
4. **Abrí el reporte HTML a mano.** El asistente te da la ruta del archivo (por defecto en `/tmp/chaos-iol/`). Abrilo en el navegador con doble clic, o con `xdg-open <ruta>` en Linux y `open <ruta>` en macOS.

Sin asistente, solo el diagnóstico: `./bin/chaos-iol attack --fixture tech-heavy`.

### Opción 2: en claude.ai (servidor ya desplegado)

1. En claude.ai: *Customize, Connectors, Add custom connector*.
   - URL: `https://chaos-iol.onrender.com/mcp`
   - Autenticación: **No sign-in**, y agregá el header `authorization` con el valor `Bearer 191db4216f0e7e602f1d0a9b09c1267495145a657086483479c12af27de7355c` (token de demo, válido solo durante la evaluación).
2. En un chat nuevo, activá el conector (botón **+**, *Connectors*) y pegá el mensaje de arriba con el portafolio de ejemplo.
3. El reporte aparece en la respuesta. No hay archivo que abrir.

La primera llamada puede tardar cerca de un minuto si el servidor estaba dormido.

### Resultado esperado

| Paso | Resultado |
| --- | --- |
| `run_chaos_attack` | Peor escenario: caída de la tecnología de EE.UU., −22,65 % (−US$ 2.265,03). Alerta de falsa diversificación |
| `find_antidote`, `CASH_INJECTION` | Propuesta #1: comprar GLD por US$ 14.292,98. Lleva el peor escenario a −8,00 %, con un efecto lateral listado. Siguen XLE y KO |
| `find_antidote`, `ZERO_CASH_SWAP` | Propuesta #1: vender 5 NVDA a US$ 200 y comprar GLD. Parcial: llega a −19,59 % |
| `generate_chaos_report` | Reporte HTML |

Hay que nombrar chaos-iol en el mensaje para que el asistente lo elija. Cuántos pasos encadena depende del asistente, y no opera sin tu confirmación.

### Con tu cuenta real de IOL

Agregá también el conector de IOL (`https://mcp.invertironline.com`, modo solo lectura o con confirmación de órdenes) y pedí lo mismo sin pegar el JSON: el asistente lee tu portafolio solo. Con datos reales, usá un servidor propio o el modo local.

### Referencia

**Servidor propio:** para desplegar tu propia instancia, usá el `Dockerfile` y las opciones `--http`, `PORT` y `CHAOS_HTTP_TOKEN` de la tabla de Configuración. claude.ai necesita una URL pública con HTTPS.

**Herramientas MCP:** `list_chaos_scenarios`, `run_chaos_attack`, `find_antidote` (modos `CASH_INJECTION` y `ZERO_CASH_SWAP`) y `generate_chaos_report` (HTML). La entrada es plana:

```json
{ "positions": [{"symbol": "SPY", "quantity": "10", "market_value": "5000.00", "currency": "USD"}],
  "cash_ars": "0", "cash_usd": "1000.00", "fx_rate_ccl": "1762.00" }
```

Montos, cantidades, precios y `fx_rate_ccl` (pesos por dólar) son strings decimales. Ratios y shocks son fracciones (`-0.08` es −8 %). En `quotes`, `price` es el precio **por unidad**.

## Configuración

Cada opción tiene una variable de entorno equivalente. La opción de línea de comandos gana.

| Opción | Variable | Tipo | Por defecto | Descripción |
| --- | --- | --- | --- | --- |
| `--timeout` | `CHAOS_TIMEOUT` | duración | `5s` | Límite de cada corrida |
| `--workers` | | entero | núcleos disponibles | Workers paralelos por escenario |
| `--report-dir` | `CHAOS_REPORT_DIR` | ruta | `<tmp>/chaos-iol` | Directorio de los reportes HTML |
| `--log-level` | `CHAOS_LOG_LEVEL` | texto | `info` | `debug`, `info`, `warn` o `error` |
| `--http` | `PORT` | dirección | vacío (stdio) | Sirve HTTP en esa dirección, o `:PORT` |
| | `CHAOS_HTTP_TOKEN` | texto | | Token bearer, 32 caracteres o más. Obligatorio con `--http` |
| `--http-no-auth` | | bool | `false` | HTTP sin token. Solo para pruebas locales |

Códigos de salida: `0` éxito, `1` error de ejecución, `2` uso o entrada inválida.

## Problemas conocidos y límites

- **Los números son supuestos.** Betas, shocks y liquidez son calibraciones, no hechos.
- **Catálogo acotado** (35 instrumentos). Un activo desconocido se evalúa sin exposición medida y genera una advertencia. Si más del 20 % de lo invertido (sin efectivo) está en esos activos, el aviso va primero y el resultado puede subestimar el riesgo. Las opciones sobre acciones argentinas no están modeladas. Algunas especies dólar de IOL usan una base distinta de la del catálogo (por ejemplo `GOGLD`, cuya base es `GOGL` y no `GOOGL`): si una especie cae en fallback, hay que agregar esa base a `assets_byma.json`.
- **Una operación por propuesta:** una compra con una sola fuente. No arma un rebalanceo de varias posiciones.
- **Swap parcial:** vende como máximo el 50 % de una posición, así que en carteras muy concentradas puede no llegar al objetivo. La propuesta lo marca como parcial.
- **Sin cotización**, la propuesta marca `quantity_requires_quote` en lugar de inventar una cantidad. Con el mercado cerrado IOL suele devolver el último precio de cierre: pedile al modelo que use ese precio y el reporte lo registra en `quote_price_used`.
- **El tamaño del hedge puede ser grande.** Un libro concentrado en US tech cubierto con un activo de beta bajo necesita mucho capital para llegar al target: sobre una cartera de ~USD 15.500 con 62 % tech, las propuestas de `CASH_INJECTION` van de unos USD 12.500 a 42.000. No es un error de cálculo, es la aritmética de cubrir un libro concentrado con dinero nuevo; `ZERO_CASH_SWAP` acota el tamaño a la posición que financia.
- **Solo USD** como moneda base. Los pesos se muestran junto a los dólares.
- **Render, plan gratis:** el servicio se duerme tras 15 minutos sin uso y la primera llamada tarda cerca de un minuto. Abrí `/healthz` antes de una demo.

## Extensiones futuras

- **Cobertura de todos los activos de IOL.** Hoy el catálogo tiene 35 instrumentos y el resto se estima por el nombre (`heuristic`) o queda como desconocido. La extensión es cargar el perfil de riesgo de todos los tickers que opera IOL (acciones, CEDEARs, bonos, LECAPs y fondos), para que ningún activo quede sin medir.
- **Reporte en varios idiomas.** El reporte HTML está en inglés. La extensión es generarlo en el idioma del usuario (por ejemplo español, inglés y portugués), incluyendo los nombres de los escenarios, las advertencias y las propuestas.
