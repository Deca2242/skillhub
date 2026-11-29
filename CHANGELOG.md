# Registro de cambios

Los cambios importantes de skillhub se registran en este archivo siguiendo
[Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/).

## [Unreleased]

### Añadido

- Inventario de skills por agente, detección de actualizaciones desde GitHub y revisión del diff antes de aprobarlas (versión 1).
- Gestión de skills desde una interfaz: instalar, activar, desactivar, enlazar y eliminar; historial para deshacer cambios y recuperar operaciones interrumpidas (versión 2).
- Búsqueda y exploración del catálogo público de skills.sh desde la interfaz interactiva y la línea de comandos.
- Eliminación reversible de skills globales y de copias independientes del proyecto actual.
- Opción `skillhub --version` y configuración para generar binarios de Linux y sus sumas SHA-256.

### Cambiado

- Inventario y comprobaciones más eficientes; límites de tiempo y tamaño en las consultas externas.
- Interfaz de terminal más fluida al cargar datos y revisar cambios; ayuda de la línea de comandos organizada por grupos, con ejemplos y autocompletado.

### Corregido

- Validación de rutas y enlaces, y limpieza de copias incompletas cuando falla una operación.
