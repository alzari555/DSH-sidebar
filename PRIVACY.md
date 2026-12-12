# Política de privacidad — DSH Sidebar

Última actualización: 11 de diciembre de 2026

DSH Sidebar es un complemento de Firefox que muestra la interfaz web de
DeepSeek Harness (DSH) en una barra lateral.

## Qué datos trata el complemento

1. **Página activa (opcional).** Cuando activás el interruptor "Web: ON" en la
   barra lateral, el complemento lee el título, la URL y el texto visible de la
   pestaña que tenés abierta y los escribe en un archivo local del equipo
   (`~/.dsh/active-page.json`) para que tu propia instalación de DSH pueda
   responder preguntas sobre esa página.
2. **Preferencias.** El estado del interruptor y la configuración de la barra
   lateral se guardan localmente con `browser.storage`.

## Qué NO hace

- No envía datos a ningún servidor del desarrollador. No hay telemetría,
  analítica, cuentas ni identificadores publicitarios.
- No vende ni comparte datos con terceros.
- No accede a contraseñas, formularios, historial ni marcadores.

## Dónde van los datos

Todo queda en tu equipo. El servidor de DSH escucha únicamente en la interfaz
local (`127.0.0.1`) y el complemento solo se conecta a esa dirección. El archivo
`active-page.json` lo lee exclusivamente tu instalación local de DSH.

Podés desactivar la lectura de la página activa en cualquier momento desde el
interruptor de la barra lateral, y borrar el archivo `~/.dsh/active-page.json`
cuando quieras.

## Contacto

Incidencias y consultas: https://github.com/alzari555/dsh-sidebar/issues

---

# Privacy Policy — DSH Sidebar

DSH Sidebar is a Firefox extension that displays the DeepSeek Harness (DSH) web
UI in a sidebar.

**Data handled:** when you enable the "Web: ON" toggle, the extension reads the
title, URL and visible text of your active tab and writes them to a local file
(`~/.dsh/active-page.json`) so your own DSH installation can answer questions
about that page. Sidebar preferences are stored locally via
`browser.storage`.

**No data is sent to the developer.** No telemetry, analytics, accounts or
advertising identifiers. No data is sold or shared with third parties. No access
to passwords, forms, history or bookmarks.

**All processing is local.** The DSH server listens only on `127.0.0.1` and the
extension connects only to that address. You can disable active-page reading at
any time from the sidebar toggle.
