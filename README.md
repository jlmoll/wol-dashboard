# Pulso

Panel web para registrar dispositivos, comprobar si responden por TCP y enviar paquetes Wake-on-LAN.

## Desarrollo

```bash
pnpm install
docker compose up --build
```

El backend usa SQLite persistente en el volumen `wol_data`. Usa `network_mode:
host` para poder enviar el broadcast WOL a la LAN; el frontend accede a la API
mediante `host.docker.internal`.

La aplicación es web y no incluye cliente móvil.

## Apagado remoto

Configura `HOME_LLM_BASE_URL` con el origen de la API Home LLM y `REMOTE_PC_MAC` con la MAC Ethernet del PC que ejecuta el daemon. En producción, el Compose de infraestructura ya configura la URL interna de la API. Pulso muestra los botones en la tarjeta de esa MAC. El servidor y el daemon de Pulso gestionan las órdenes. Home LLM es una integración opcional para mostrar su actividad. Configura `REMOTE_PC_MAC` y vincula una vez el daemon de Windows desde **Gestionar**. No hay credenciales por navegador. Los dispositivos con acceso al panel pueden enviar órdenes de apagado. Para apagar Windows, el daemon debe tener `allowShutdown: true`.

### Vinculación del daemon de Windows

Publica `windows/Pulso.Agent.csproj` para `win-x64`. En **Gestionar** en
Pulso, genera un código de vinculación. Inicia `Pulso.Agent.exe --pair
https://pulso.nigulet.es C:\ruta\config.local.json` y pega el código en
la entrada estándar. Solo se usa una vez. Configura `allowShutdown` en
`true` para el apagado real y registra el inicio de sesión con
`windows/Register-Pulso.ps1`. El ajuste opcional `games` acepta nombres
de ejecutables que se anuncian como actividad y aplazan el apagado por
inactividad.

Si está instalado el worker de Home LLM, Pulso puede avisarle localmente antes
de apagar para que devuelva una inferencia activa a la cola.
