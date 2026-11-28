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

Configura `HOME_LLM_BASE_URL` con el origen de la API Home LLM y `REMOTE_PC_MAC` con la MAC Ethernet del PC que ejecuta el daemon. En producción, el Compose de infraestructura ya configura la URL interna de la API. Pulso muestra los botones en la tarjeta de esa MAC. En producción, Pulso envía las órdenes por un socket local compartido con Home LLM. En un Compose local, usa `HOME_LLM_SHUTDOWN_TOKEN` en el archivo `.env` privado. Los dispositivos con acceso al panel pueden enviar órdenes de apagado. Para apagar Windows, el daemon debe tener `allowShutdown: true`.
