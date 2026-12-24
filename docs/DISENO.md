# Dirección visual (Reference lock)

Líder: Axiom «sala de máquinas» (Refero `39f9e47d-d764-4326-b9e6-0dea27b9c2e0`). Rasgo prestado: portadas con
degradado inferior y controles de vidrio de OpenSea (`61804dea-d56d-48b8-9e18-e4d14da6bb36`). Patrón de logs de
Laravel Cloud (`ed5f286a-f231-4742-883f-44d032645db9`). Solo principios; no se copian logos ni textos.

## Tokens
| Rol | Valor |
|---|---|
| canvas / well / card / control | `#090B10` / `#0C0F15` / `#0F121A` / `#12161F` |
| rule / edge | `#1B2030` / `#262C3F` |
| text / muted / dim | `#F4F6FB` / `#A4AABC` / `#6F768A` |
| accent (cobalto) | `#4C6BFF`, hover `#1D3FD6` |
| ready (ámbar, solo «listo») | `#F5B32E` |
| ok / bad (solo estado real) | `#30A46C` / `#E24756` |

Tipografía: Geist (interfaz), mono para logs, IDs y métricas; pesos 400/500. Radios: controles 6, tarjetas 10, tiles de
juego 8. Movimiento: 150 ms `cubic-bezier(.4,0,.2,1)`, siempre con `prefers-reduced-motion`.

## Rechazos
Píldoras con puntito, etiquetas en mayúsculas sobre cada título, filas de tarjetas idénticas, degradados morados,
KPI gigantes, anillos decorativos, copiar logos o textos de terceros.

## Marca
Logo «Paja» en `assets/brand/`. Neutros cálidos de marca: hueso `--brand` `#EDE8DF` y grafito `--brand-ink` `#1F1E1B`. No sustituyen al acento de interfaz (`--accent`) ni al ámbar «listo» (`--ready`). Hasta 32 px se usa el corte `favicon` del símbolo.
