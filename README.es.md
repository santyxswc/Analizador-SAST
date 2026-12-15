# sink-php

[English](README.md) | **Español**

Análisis de taint interprocedimental para PHP y Laravel, distribuido como un único binario de Go.

El nombre viene del análisis de taint: un *sink* (sumidero) es la función peligrosa a la que nunca debe llegar un dato no confiable.

> **Estado: pre-alfa.** Ya funciona la primera rebanada de punta a punta: el escáner recorre un proyecto, analiza cada archivo PHP y reporta datos de la petición que se escriben directamente en la respuesta, en texto o SARIF. El motor de taint todavía no está; la [hoja de ruta](#hoja-de-ruta) muestra qué llega en cada release.

## Pruébalo

Para compilar necesitas Go y un compilador de C, porque el parser se enlaza con cgo.

```console
$ go build -o sink-php ./cmd/sink-php
$ ./sink-php scan testdata/cases
testdata/cases/xss_direct.php:4:6: Value read from $_GET is written to the HTML response without escaping. [php/reflected-xss]
    echo $_GET['q']; // expect: php/reflected-xss
...
14 findings in 3 files
$ ./sink-php scan --format sarif -o results.sarif --stats ruta/al/proyecto
```

El código de salida es 0 cuando no se reporta nada, 1 cuando hay hallazgos y 2 cuando el escaneo no pudo ejecutarse. `--stats` imprime cuántos archivos se analizaron y cuántos tenían sintaxis que el parser no entendió.

## Qué es

sink-php es una herramienta de línea de comandos de análisis estático (SAST). Sigue los datos controlados por el usuario desde donde entran al programa (fuentes) hasta las funciones peligrosas que pueden alcanzar (sumideros), entre funciones y entre archivos, y reporta:

- Inyección SQL (CWE-89)
- Cross-site scripting reflejado (CWE-79)

Cada hallazgo lleva su traza completa, desde la fuente y por cada paso de propagación hasta el sumidero, y se emite en SARIF para que GitHub Code Scanning muestre el camino.

## Por qué otro analizador

- CodeQL, el motor del análisis de código nativo de GitHub, no soporta PHP.
- Semgrep Community Edition limita el seguimiento de taint a una sola función.
- Psalm hace análisis de taint de programa completo para PHP y es la referencia contra la que se mide este proyecto.

sink-php no pretende ser el primero. Sus objetivos son más acotados:

- Un solo binario, sin runtime de PHP ni instalación con Composer para escanear un proyecto.
- Un modelo de Laravel que conecta los controladores con las vistas Blade, de modo que `{!! $name !!}` se rastrea hasta la petición que lo produjo.
- Hallazgos que se explican solos: el camino completo de la fuente al sumidero, en la terminal y en Code Scanning.
- Un benchmark reproducible que publica dónde falla la herramienta, no solo dónde acierta.

## Cómo funciona

```mermaid
flowchart LR
    A[Archivos PHP y Blade] --> B[Frontend<br/>tree-sitter]
    B --> C[IR de tres direcciones]
    C --> D[CFG por función]
    D --> E[Símbolos y<br/>grafo de llamadas]
    E --> F[Motor de taint<br/>resúmenes y punto fijo]
    R[Reglas YAML] --> F
    F --> G[Filtros<br/>supresiones, baseline, severidad]
    G --> H[SARIF, JSON, texto]
```

Las decisiones que dan forma al análisis:

- **El taint tiene tipos.** Un valor está contaminado para `sql`, para `html` o para ambos. `htmlspecialchars` limpia `html` y deja `sql`; `intval` limpia los dos. Una sola marca de "sanitizado" dejaría pasar `htmlspecialchars($_GET['q'])` dentro de una consulta SQL.
- **Los sumideros son posiciones de argumento.** En `prepare($sql)` la cadena de la consulta es sumidero y los parámetros enlazados no. Las consultas preparadas no son sanitizadores: concatenar dentro de `prepare()` sigue siendo inyección.
- **Resúmenes de función.** Cada función se resume una vez (qué parámetro llega a qué sumidero o al valor de retorno) y el resumen se aplica en cada sitio de llamada, de abajo hacia arriba sobre el grafo de llamadas.
- **Blade se compila a PHP.** Las plantillas se bajan a PHP conservando los números de línea y las analiza el mismo pipeline. Cada vista se convierte en una función cuyos parámetros son los datos pasados a `view()`.
- **Las reglas son datos.** Fuentes, sumideros y sanitizadores viven en YAML. Agregar un CWE no debería requerir tocar el motor.

## Hoja de ruta

| Release | Qué entrega |
| --- | --- |
| v0.1.0 | Rebanada de punta a punta: CLI, parseo con tree-sitter, una regla sintáctica, SARIF subido a Code Scanning |
| v0.2.0 | IR de tres direcciones, grafos de flujo de control, análisis de taint dentro de una función, trazas |
| v0.3.0 | Tabla de símbolos, grafo de llamadas, análisis entre funciones y archivos |
| v0.4.0 | Fuentes y sumideros de Laravel, soporte de Blade, flujos del controlador a la vista |
| v0.5.0 | SARIF completo (caminos, severidad, huellas), supresiones, baseline, GitHub Action |
| v1.0.0 | Benchmark contra Psalm y Semgrep CE, corpus de regresión con CVE reales, release firmado |

## Alcance de la 1.0

Dentro del alcance:

- CWE-89 y CWE-79 reflejado.
- Sintaxis de PHP 8.x: PHP puro (superglobales, mysqli, PDO) y Laravel (Request, DB y query builder, Blade).
- Análisis entre funciones y archivos, con una traza por hallazgo.

Fuera del alcance, y documentado como limitación conocida:

- XSS almacenado y de segundo orden, XSS en el DOM y el escape que depende del contexto HTML (atributo, script, URL).
- `eval`, variables variables (`$$x`), llamadas dinámicas, reflexión, `extract()` e includes con ruta dinámica.
- Alias y referencias (`&$x`), y sensibilidad a caminos más allá de guardas simples.
- Otros frameworks. Más CWE llegan después de la 1.0 como reglas YAML.

sink-php no es sólido (sound) ni pretende serlo. Cero hallazgos no significa que el código sea seguro.

## Uso responsable

Ejecuta sink-php sobre código propio o que estés autorizado a evaluar. Reproduce cualquier hallazgo solo en tu propio entorno, repórtalo en privado a los mantenedores y no publiques detalles antes de que exista un parche. Probar sistemas sin autorización puede ser delito; en Colombia, la Ley 1273 de 2009 tipifica el acceso abusivo y la interceptación de datos.

## Licencia

Apache-2.0. Consulta [LICENSE](LICENSE).
