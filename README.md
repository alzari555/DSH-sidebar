# DSH Sidebar & Wake Bridge for Firefox

Extensión de barra lateral (Sidebar) para navegadores de la familia Firefox (Firefox, Zen Browser, LibreWolf, Waterfox) que integra la interfaz web de **DeepSeek Harness (DSH)** con encendido bajo demanda y sincronización de pestaña activa.

## 🚀 Instalación en 1 Línea (Zero-Config)

### 1. Instalar la extensión
Carga el archivo `dsh-sidebar.xpi` en Firefox (`about:addons` > "Instalar complemento desde archivo") o desde la tienda de complementos AMO.

### 2. Configurar el puente
Abre la barra lateral en Firefox. Si es la primera vez, verás un cartel con el comando para tu sistema. Solo cópialo y ejecútalo en tu terminal:

#### En Windows (PowerShell):
```powershell
irm https://raw.githubusercontent.com/alzari555/dsh-sidebar/main/setup.ps1 | iex
```

#### En Linux / macOS:
```bash
curl -fsSL https://raw.githubusercontent.com/alzari555/dsh-sidebar/main/setup.sh | bash
```

¡Listo! El script configura el manifest de Native Messaging de Firefox, instala el puente en `~/.dsh/bin/` y la barra lateral se activa sola al instante.

---

## ✨ Características
- **Zero RAM en reposo:** Si no estás usando DSH, se apaga solo tras un período de inactividad configurable.
- **Wake on Click:** Botón directo en la barra para encender DSH cuando lo necesitas.
- **Web: ON / Contexto Activo:** El modelo de IA puede leer el contenido de la pestaña que tienes abierta al lado del chat mediante el plugin de DSH incluido (`get_active_webpage`).
