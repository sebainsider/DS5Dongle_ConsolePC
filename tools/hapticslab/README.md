# DS5 Haptics Lab 1.6

Compará un DualSense conectado directamente por USB con el mismo mando a través de una Pico 2 W. Elegí **Frecuencia** para comparar el cable con H1 de 20 a 100 Hz. **En la mano** permite puntuar la vibración y **Sobre la mesa** hace una prueba corta con el acelerómetro. Cada modo guarda sus resultados por separado. Necesitás Windows 10 u 11 para x64. No hace falta instalar Python, Go ni controladores adicionales para ejecutar el programa.

## Empezá por acá

1. Si estás usando una versión anterior, pulsá **Cerrar aplicación** al pie de su página antes de abrir la 1.6. Ambas usan la misma carpeta de sesiones. Extraé el ZIP en una carpeta nueva. Ejecutá `DS5-Haptics-Lab-1.6.exe`. Se abre una página local en el navegador, sin consola. Arriba a la derecha aparece **Sesión local · 1.6**. Si se cerró la pestaña, volvé a ejecutar el programa. El ejecutable es experimental y no tiene firma digital.
2. Cerrá Steam, DSX, juegos, emuladores y el configurador del dongle. Desenchufá los auriculares y los demás mandos. En Windows, habilitá el dispositivo de reproducción del DualSense y permití el modo exclusivo. No hace falta elegirlo como salida predeterminada.
3. Elegí un modo arriba. Usá el mismo DualSense, el mismo puerto USB y el mismo volumen. Mantené la ganancia háptica en 1,0 y los mismos ajustes al comparar ambos firmwares.

## Diagnóstico del filtro en la versión 1.6

En **Sobre la mesa**, medí 36 segundos por cable y 36 segundos con H1. Para comparar con el barrido anterior, dejá el cable enchufado al mando y desconectalo solo de la PC al pasar al dongle. Conservá Real Time, búfer 48, paquete doble y ganancia 1,0. Si tenés mediciones previas, descargalas antes de reemplazarlas. No hace falta medir el estable ni repetir Frecuencia.

En Resultados, **bit LPF** indica si el bit 1 del byte 55 del reporte USB 0x01 se mantuvo en 0 o 1, cambió (mixto) o no se registró en una captura anterior. Se cuenta una lectura por marca de tiempo. Awalol lo asocia tentativamente con el filtro de los actuadores. La lectura es pasiva y no confirma por sí sola el estado del filtro ni el procesamiento del acelerómetro. No se envían comandos nuevos. El JSON exportado de mesa y frecuencia incluye LPF en cada muestra nueva y LPFCounts con los totales de ceros y unos. Los CSV mantienen el formato anterior.

## Frecuencia · Cable contra H1

Reservá unos 12 minutos. Cada pasada reproduce 5 min 24 s de señal, más el tiempo de abrir el mando y guardar cada bloque. Asegurate de que el mando tenga batería suficiente. La configuración de la comparación original fue Real Time, búfer 48, paquete doble y ganancia 1,0. Si querés contrastar con esa sesión, conservá esos ajustes. Solo se admite el firmware 71546bd-h1 para la segunda pasada.

1. Desenchufá el dongle. Conectá el DualSense por USB directo y apoyalo boca arriba en una superficie firme. Marcá su posición y dejá el cable flojo. No sostengas el mando durante esta prueba.
2. Elegí **Frecuencia** y pulsá **Detectar mando**. Si Windows muestra Speakers · DualSense Wireless Controller como dispositivo predeterminado, también podés usar **Comprobar salida predeterminada**. Verificá que la salida sea la del mando. Pulsá **Medir cable**. Hace falta una nueva referencia aunque hayas completado la prueba corta.
3. Esperá **CABLE GUARDADO** con 9 de 9. Desconectá solo el extremo del cable que va a la PC. Dejá el resto como estaba. Conectá el dongle al mismo puerto, enlazá el mando y esperá a que Windows lo reconozca. Mantené el volumen, los apoyos y la posición del cable. Volvé a detectar y pulsá **Medir H1**.
4. Con **BARRIDO COMPLETO**, pulsá **Descargar ZIP**. Podés navegar por los lados y los picos sin volver a medir. Cada filtro muestra nueve frecuencias. El archivo incluye todos los filtros y ambas conexiones.
5. Si algún bloque salió mal, detectá la misma conexión, elegí el bloque al pie de la curva y pulsá **Repetir**. El reemplazo se guarda al terminar. Exportá antes si querés conservar la copia anterior.

El programa guarda cada bloque en `%LOCALAPPDATA%\DS5-Haptics-Lab\frecuencia-v1`. Podés detener el barrido con Esc o con el botón Detener. Si se perdió la conexión o cerraste la aplicación, abrila de nuevo, detectá la conexión pendiente y pulsá Retomar. Se repite solo el bloque interrumpido y se continúa con los que falten. El ZIP parcial permite compartir lo guardado. **Borrar barrido** elimina únicamente los bloques de frecuencia locales.

### Cómo leer la curva

El primer bloque usa la referencia de 80 Hz en ambos lados a pico 6000 para verificar la respuesta. Siguen 20, 30, 40, 50, 60, 70, 90 y 100 Hz. Cada bloque tiene 2 s de reposo y tres vueltas. En cada vuelta se prueban los picos PCM 6000, 500, 1600 y 4000, primero en el actuador izquierdo y después en el derecho. Son 216 pulsos por conexión. Los canales frontales permanecen en silencio.

Se ajusta cada tono con las marcas de tiempo originales del sensor y el método de la prueba de mesa, sin remuestrear. El gráfico compara la mediana RMS de tres repeticiones en las mismas unidades del acelerómetro. Las frecuencias son las del estímulo háptico. La tasa de lectura del sensor se registra por separado. El porcentaje equivale a 100 × (H1 / cable − 1). Si alguna lectura es débil, incompleta o variable, se omite el porcentaje y se corta la línea en ese punto. Una diferencia positiva indica una lectura mayor del acelerómetro con H1. El promedio interno de las muestras puede depender de la conexión. Los valores se muestran sin compensación. No demuestra una mejora de fidelidad ni mide la latencia.

El archivo `DualSense-frecuencia.zip` incluye `comparacion.csv` con las 72 filas, sus repeticiones, umbrales y tasas de lectura, `frecuencia.json` con protocolo, ajustes, marcas de tiempo y muestras, y un CSV de acelerómetro por conexión medida. El tiempo de PC vuelve a cero al empezar cada bloque. El JSON incluye el nombre y el identificador local de la salida de audio. Revisalo antes de compartirlo.

## En la mano · Prueba subjetiva

1. Podés empezar por cable directo o por el dongle enlazado. Pulsá **En la mano** y **Detectar mando**. Comprobá que la salida de audio corresponda al DualSense. Podés hacer esta prueba aunque nunca hayas usado el acelerómetro.
2. Pulsá **Probar todo · 26 s** o **Probar · 6 s** junto al bloque que quieras repetir. Tenés dos segundos para sostener el mando como cuando jugás. Dejá el cable flojo y tratá de mantener el mismo agarre en ambas conexiones. Podés mover el mando. El programa reproduce los pulsos en los canales hápticos sin registrar el acelerómetro.
3. Hay seis bloques de cuatro segundos cada uno. Todos incluyen tres pulsos. El bloque **Fuerte** alcanza el nivel más alto de la secuencia. Empezá por **Muy suave**. Si la sensación te incomoda, soltá el mando y pulsá **Detener** o **Esc** con la pestaña activa.
4. Cuando termine la reproducción, puntuá el pulso más intenso de cada bloque de 0 a 5. Usá 0 si no lo sentiste y 5 si fue muy fuerte. Una casilla sin puntuar queda vacía en el CSV. Podés repetir cada bloque y corregir la puntuación. El programa conserva la anterior hasta que la cambies.
5. Cambiá de conexión, pulsá **Detectar mando** y repetí los mismos bloques. Compará la intensidad en las columnas Cable, Estable y H1. Un valor más alto indica que lo sentiste más fuerte. Para parecerse al cable interesa que las sensaciones coincidan. Las puntuaciones dependen del agarre y de tu percepción.
6. **Descargar CSV** exporta las puntuaciones de los bloques reproducidos en `DualSense-subjetiva.csv`. **Borrar prueba subjetiva** elimina solo la copia local de esta prueba.

Los niveles siguientes son picos de la señal PCM de 16 bits. La fuerza física depende del mando y de cómo lo sostenés.

- **Muy suave**, 80 Hz con picos 200, 500 y 1000. Fijate cuántos pulsos distinguís.
- **Media**, 80 Hz con picos 2000, 4000 y 6000.
- **Fuerte**, 80 Hz con picos 10000, 16000 y 24000. El último equivale al 73 % de la escala digital.
- **Frecuencia baja**, tres pulsos de 45 Hz con pico 6000.
- **Frecuencia alta**, tres pulsos de 160 Hz con pico 6000. Compará su textura con la de 45 Hz.
- **Impactos**, tres golpes breves de 70 Hz con pico nominal 16000 y caída progresiva. Primero la mano izquierda, después la derecha y por último ambas.

## Sobre la mesa · Prueba con acelerómetro

1. Apoyá el mando boca arriba en una superficie estable. Marcá su posición, dejá el cable flojo y evitá tocar el mando o mover el escritorio. Dejá el mismo volumen en Windows. Usá el mismo mando y el mismo puerto para cada pasada.
2. **Cable.** Desenchufá el dongle. Conectá el DualSense directamente con un cable USB de datos. Pulsá **Detectar mando**, revisá el nombre de la salida y pulsá **Medir 36 s**. Esperá el aviso **GUARDADA EN DISCO** antes de desenchufar. El enlace **Ver tabla de resultados** aparece con la primera medición válida. También podés descargar el ZIP en este momento.
3. **Dongle.** Una vez guardada la referencia, podés pulsar **Cerrar aplicación** antes de cambiar la conexión. Desconectá el cable del DualSense, enchufá el dongle y enlazá el mando. Si cerraste el programa, volvé a abrirlo y comprobá que diga **SERIE RECUPERADA**. Cuando Windows reconozca el dispositivo, pulsá **Detectar mando** y **Medir 36 s**. Podés medir primero cualquiera de los dos firmwares compatibles. Dejá la ganancia háptica en 1,0. Mantené iguales el polling, el búfer y los paquetes en ambos firmwares. Como punto de partida podés usar 500 Hz, búfer 32 y paquete simple. Si necesitás cambiar algo, guardalo desde el configurador, reconectá el USB y cerrá el configurador antes de detectar de nuevo.
4. **Segundo firmware opcional.** Si querés comparar el estable con H1, instalá la otra versión en la Pico 2 W y repetí el paso anterior. Con la placa desconectada mantené BOOTSEL, conectala al USB y copiá únicamente el archivo UF2 elegido en la unidad de la placa. Los archivos son para la Raspberry Pi Pico 2 W. La aplicación solo mide y nunca graba el firmware. Para volver al estable, hacé lo mismo con el archivo sin el sufijo `-h1`.
5. Pulsá **Descargar mediciones**. Con dos mediciones ves la diferencia por tono respecto del cable. Con tres, la última columna indica qué firmware se acercó más cuando la evidencia alcanza. Volver a medir con éxito la misma conexión reemplaza su resultado, así que descargá primero los datos si querés conservarlos. Las mediciones no salen de tu equipo salvo que decidas compartir el ZIP.

## Cómo se guarda la serie

Cada detección y medición abre un proceso independiente que termina antes del aviso de guardado. Si se corta el USB durante una medición, esperá a que Windows reconozca el dispositivo y volvé a detectar y medir. Los resultados completos anteriores siguen disponibles.

En la barra de direcciones del Explorador de archivos de Windows, pegá `%LOCALAPPDATA%\DS5-Haptics-Lab`. Ahí se guardan la serie de la mesa en `sesion.json`, las puntuaciones en `subjetiva.json` y el registro de actividad y errores en `diagnostico.log`. La versión 1.2 puede recuperar las mediciones de mesa guardadas por la 1.1. La versión 1.0 solo guardaba la serie en memoria. Si se cerró sin exportar, hace falta repetir esa medición.

- **Cerrar aplicación** al pie de la página permite salir y retomar más tarde. Si cerrás solo la pestaña, el programa termina tras unos 30 minutos de inactividad.
- **Nueva serie** elimina la copia local de las mediciones después de pedir confirmación. Conservá el ZIP si querés tener una copia aparte.
- **SOLO EN MEMORIA** indica que falló el guardado. Descargá el ZIP antes de salir y verificá que haya espacio en el disco.
- Si se interrumpe la aplicación, volvé a abrir el ejecutable y usá la pestaña nueva. El registro puede ayudar a identificar el último paso completado. Revisá su contenido antes de compartirlo.

## Qué conviene mirar en la medición de mesa

- Buscá las filas de **80 Hz con pico 200 y 500**. Son las más sensibles al redondeo de H1. El valor 200 ronda el 0,61 % del máximo PCM. Es posible que quede por debajo del ruido mecánico o del sensor.
- Mirá las filas de pico 6000 de ambos lados. Sirven como control. Si también cambian mucho, repetí la referencia por cable antes de atribuir la variación al firmware. El peso del cable, los apoyos y el estado del mando influyen en la medición.
- Una barra más larga indica más movimiento. Para imitar al cable interesa la menor distancia al valor de referencia. Una fila se considera dudosa si hay pocas lecturas, variación excesiva o señales demasiado débiles.
- La prueba mide vibración sostenida en la carcasa. El sensor está dentro del mando y puede no detectar diferencias que sí existen en las empuñaduras. No se mide el tiempo real hasta el movimiento, el audio de los auriculares ni la resistencia de los gatillos.

## Si algo falla

- **No aparece el mando.** Probá otro cable de datos o cerrá los programas que toman el mando en exclusiva. Si usás HidHide comprobá que Windows y la herramienta puedan ver el dispositivo físico. El Bluetooth directo de la PC queda fuera de esta prueba.
- **Salida de audio.** Comprobá que Altavoces del DualSense esté habilitado en Sonido. Desactivá la virtualización y cerrá programas que reproduzcan audio allí. Se usa WASAPI exclusivo con cuatro canales PCM de 16 bits a 48 kHz. Se prioriza el identificador de contenedor y luego el nombre del mando. Si el DualSense es la salida predeterminada, podés usar Comprobar salida predeterminada. Si aparece una lista, elegí únicamente la salida del DualSense y pulsá Comprobar salida. Si falta, abrí mmsys.cpl con Win + R, entrá en Reproducción y activá Mostrar dispositivos deshabilitados con clic derecho. Habilitá la salida del mando y volvé a detectar. Verificá el nombre en pantalla antes de medir.
- **El mando no vibra o el control falla.** Desconectalo por completo y reconectalo. Revisá el volumen y que el mando no esté silenciado. Apagá otros mandos y desconectá auriculares. No subas la ganancia para forzar un resultado.
- **Faltan muestras.** Evitá hubs, acercá la placa al mando y repetí. Si sigue fallando, anotá el mensaje que aparece y la versión detectada. Si una sola fila aparece incompleta, el resto puede seguir siendo útil.

## Método y datos de la prueba con acelerómetro

La señal tiene 2 s iniciales de reposo y tres vueltas de ocho pulsos de 1,05 s, separados por 0,35 s y con rampas de 25 ms. Cada pulso usa un solo lado. El frente de audio queda a cero. Se registra el reporte USB 0x01 y se descartan las marcas de tiempo consecutivas repetidas. Se usa la marca del sensor de 3 MHz para ajustar una senoide y un desplazamiento constante en cada eje, y el reloj de la PC para seleccionar los 600 ms centrales de cada pulso, entre 310 y 910 ms desde el comienzo previsto.

La amplitud de cada pulso es la raíz de la suma de cuadrados de los valores RMS de los tres ejes a la frecuencia conocida. Se expresa en unidades del acelerómetro sin calibrar. El resumen usa la mediana de tres repeticiones. El umbral heurístico incluye el nivel medido en reposo, el residuo del ajuste y un mínimo de una unidad. Se descartan ventanas con huecos de más de 40 ms o frecuencia de muestreo insuficiente. La interfaz destaca una versión si la diferencia entre los errores absolutos respecto del cable supera dos veces el margen del cable más los márgenes de ambos firmwares. Para cada medición el margen es el máximo entre el rango de repeticiones y el umbral. No es una prueba de significación estadística.

El ZIP de resultados contiene resumen.csv, resultados.json y un CSV por conexión con tiempo de PC en segundos, contador del sensor y tres ejes. No se registran botones, números de serie ni audio del micrófono. El nombre de la salida de audio queda en el JSON. Podés revisar el contenido antes de compartirlo.

## Código y reproducción

Desde esta carpeta, con Go 1.24 o superior, ejecutá `go test ./...` para verificar la señal, el análisis y el flujo de sesión con datos sintéticos. Para compilar fuera de Windows con Bash usá

    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -buildvcs=false -ldflags="-H=windowsgui -s -w" -o DS5-Haptics-Lab-1.6.exe .

El binario entregado se compiló con Go 1.25.14. Solo se conecta al navegador a través de 127.0.0.1 en un puerto aleatorio. El programa no incluye telemetría ni necesita Internet. La captura física de HID y WASAPI requiere un equipo Windows y un mando conectado. Las pruebas automatizadas no certifican ese recorrido.
