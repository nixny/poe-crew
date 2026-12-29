/* Crew · Willkommens-Animation (welcome.js). Das Logo (SVG unten) kommt aus design/willkommen/; Ablauf und Ton sind
   seit 23.12. hier von Hand gebaut (Wunsch von nixny), nicht mehr erzeugt.
   Aufruf:  crewWelcome({ sound: true, volume: 0.7, target: '.brand img', skipText: 'Klick oder Taste überspringt', onDone })
   - sound/volume: nur wenn die App-Töne an sind; im Browser ohne vorherigen Klick bleibt es still (Browser-Regel).
   - target: Selektor für das Logo, auf das der Schriftzug am Ende fliegt. Gesucht wird erst beim Flug, darum darf die Seite beim Aufruf noch leer sein.
     Während der Animation trägt <html> die Klasse cw-on, dann sind .brand img, .abrand img, .wizart img und [data-cw-target] verborgen (welcome.css).
   - Läuft nicht bei „Bewegung reduzieren“. Klick oder Taste springt ans Ende. Wann sie läuft (je Start, je Sitzung), entscheidet der Aufrufer.
   - Bis zum Aufruf: Steht im HTML <html class="cw-wait">, liegt vom ersten Bild an eine dunkle Fläche über der Seite (welcome.css), sonst blitzt sie vor
     der Animation auf. crewWelcome nimmt die Klasse weg. Läuft keine Animation, nimmt sie der Aufrufer weg, spätestens nach 5 s verschwindet die Fläche selbst.
   Ablauf (rund 2,5 s), wie ein Schwerthieb im Anime mit einem Treffer wie im Spiel:
     0,00  Tuschepunkt, der Pinsel zieht den Kreis        0,40  das Wort wird hingeschrieben
     0,90  Stille: Kreis und Wort stehen, noch ohne Schwert
     0,99  das Schwert erscheint, weit über den Kopf ausgeholt, seine Spitze blitzt auf
     1,11  Schwung: in einem Bogen von oben über das Wort, mit weichem Schweif
     1,22  Treffer (Schlag 9): Das Wort blinkt rot, der Rand glüht einmal auf, Hitmarker, weiße Splitter, Erschütterung
     1,35  das Schwert wird in einem Zug zurückgenommen und gleitet in den Kreis wie in eine Scheide
     1,62  es rastet ein (Schlag 12): Jetzt erst fällt das Wort, und der Vorhang gleitet an der Schnittkante auf:
           Dahinter liegt die Seite
     1,76  das Logo fliegt an seinen Platz, das Wort schließt sich */
(function(){
'use strict';
const SVG=`<svg id="cw-logo" xmlns="http://www.w3.org/2000/svg" viewBox="-22 -14 475 128" aria-label="Crew">
<defs>
 <mask id="cw-cm" maskUnits="userSpaceOnUse" x="-60" y="-60" width="320" height="320"><rect x="-60" y="-60" width="320" height="320" fill="#fff"/><path d="M12.40 73.86 L13.50 75.56 L14.68 77.21 L15.93 78.80 L17.25 80.34 L18.65 81.81 L20.11 83.22 L21.64 84.56 L23.23 85.82 L24.87 87.01 L26.57 88.12 L28.33 89.14 L30.15 90.05 L32.01 90.87 L33.90 91.59 L35.83 92.22 L37.78 92.76 L39.74 93.22 L41.73 93.59 L43.72 93.86 L45.73 94.03 L47.74 94.11 L49.74 94.09 L51.74 93.97 L53.73 93.75 L55.70 93.44 L57.65 93.04 L59.57 92.54 L61.47 91.96 L63.32 91.28 L65.14 90.52 L66.92 89.68 L68.65 88.75 L70.32 87.75 L71.95 86.67 L73.51 85.52 L75.02 84.30 L76.46 83.02 L77.84 81.67 L79.15 80.27 L80.38 78.81 L80.38 78.81 L79.07 80.19 L77.69 81.51 L76.26 82.76 L74.76 83.95 L73.22 85.07 L71.62 86.12 L69.98 87.10 L68.29 88.01 L66.56 88.84 L64.80 89.59 L63.00 90.27 L61.17 90.86 L59.31 91.38 L57.43 91.81 L55.53 92.16 L53.62 92.42 L51.69 92.61 L49.75 92.70 L47.81 92.71 L45.86 92.64 L43.92 92.48 L41.99 92.23 L40.06 91.90 L38.14 91.48 L36.24 90.99 L34.35 90.43 L32.49 89.77 L30.65 89.04 L28.85 88.21 L27.09 87.28 L25.38 86.26 L23.72 85.16 L22.10 83.99 L20.53 82.75 L19.02 81.43 L17.57 80.04 L16.18 78.59 L14.85 77.08 L13.59 75.50 L12.40 73.86 Z" fill="#000"/><path d="M32.78 87.41 L33.80 87.90 L34.84 88.36 L35.89 88.79 L36.95 89.19 L38.02 89.57 L39.11 89.91 L40.20 90.22 L41.31 90.50 L42.42 90.75 L43.54 90.97 L44.66 91.15 L45.79 91.30 L46.93 91.42 L48.07 91.50 L49.21 91.55 L50.35 91.57 L51.50 91.55 L52.64 91.49 L53.78 91.41 L54.92 91.29 L56.05 91.13 L57.18 90.94 L58.30 90.72 L59.41 90.47 L60.52 90.18 L61.61 89.86 L62.70 89.50 L63.77 89.12 L64.83 88.70 L65.88 88.25 L66.91 87.78 L67.93 87.27 L68.94 86.73 L69.92 86.17 L70.89 85.58 L71.84 84.96 L72.77 84.31 L73.69 83.64 L74.58 82.95 L75.45 82.23 L75.45 82.23 L74.54 82.89 L73.61 83.53 L72.66 84.14 L71.69 84.72 L70.72 85.28 L69.72 85.81 L68.72 86.31 L67.70 86.79 L66.68 87.24 L65.64 87.66 L64.59 88.06 L63.53 88.43 L62.46 88.77 L61.39 89.09 L60.31 89.37 L59.22 89.63 L58.12 89.86 L57.02 90.07 L55.92 90.24 L54.81 90.39 L53.70 90.51 L52.58 90.61 L51.47 90.67 L50.35 90.71 L49.23 90.72 L48.11 90.70 L46.99 90.65 L45.87 90.58 L44.75 90.47 L43.64 90.34 L42.52 90.18 L41.42 89.98 L40.31 89.76 L39.21 89.51 L38.12 89.24 L37.04 88.93 L35.96 88.59 L34.89 88.23 L33.83 87.83 L32.78 87.41 Z" fill="#000"/><path d="M15.42 63.58 L15.87 64.84 L16.36 66.08 L16.90 67.31 L17.48 68.52 L18.11 69.70 L18.79 70.87 L19.51 72.01 L20.27 73.13 L21.07 74.22 L21.91 75.28 L22.80 76.31 L23.72 77.31 L24.69 78.27 L25.68 79.19 L26.72 80.08 L27.79 80.93 L28.89 81.74 L30.03 82.51 L31.19 83.23 L32.36 83.94 L33.56 84.61 L34.79 85.23 L36.04 85.81 L37.32 86.34 L38.61 86.83 L39.93 87.25 L41.26 87.62 L42.61 87.93 L43.97 88.20 L45.34 88.42 L46.72 88.58 L48.11 88.70 L49.50 88.76 L50.89 88.78 L52.28 88.74 L53.67 88.65 L55.05 88.52 L56.43 88.33 L57.81 88.09 L59.17 87.81 L59.17 87.81 L57.79 88.00 L56.40 88.14 L55.02 88.24 L53.63 88.28 L52.25 88.28 L50.87 88.23 L49.50 88.14 L48.14 87.99 L46.79 87.81 L45.45 87.57 L44.12 87.30 L42.80 86.98 L41.50 86.62 L40.21 86.22 L38.94 85.77 L37.69 85.26 L36.47 84.72 L35.26 84.14 L34.08 83.52 L32.92 82.87 L31.78 82.19 L30.65 81.50 L29.54 80.77 L28.46 80.00 L27.40 79.21 L26.37 78.37 L25.37 77.51 L24.40 76.61 L23.45 75.68 L22.54 74.71 L21.67 73.72 L20.82 72.70 L20.01 71.65 L19.24 70.57 L18.50 69.46 L17.81 68.33 L17.15 67.18 L16.53 66.00 L15.95 64.80 L15.42 63.58 Z" fill="#000"/><path d="M47.78 95.44 L48.81 95.44 L49.84 95.42 L50.87 95.38 L51.90 95.31 L52.93 95.21 L53.95 95.09 L54.97 94.95 L55.98 94.78 L56.99 94.59 L58.00 94.37 L58.99 94.13 L59.98 93.86 L60.96 93.56 L61.93 93.25 L62.89 92.91 L63.84 92.54 L64.78 92.15 L65.71 91.74 L66.63 91.30 L67.53 90.85 L68.42 90.37 L69.30 89.86 L70.16 89.34 L71.01 88.79 L71.84 88.23 L72.65 87.64 L73.45 87.04 L74.23 86.41 L74.99 85.77 L75.74 85.11 L76.47 84.43 L77.17 83.74 L77.86 83.03 L78.53 82.31 L79.18 81.57 L79.81 80.81 L80.42 80.05 L81.01 79.27 L81.59 78.48 L82.14 77.68 L82.14 77.68 L81.54 78.44 L80.92 79.18 L80.29 79.92 L79.64 80.64 L78.98 81.34 L78.29 82.03 L77.59 82.71 L76.88 83.37 L76.15 84.02 L75.40 84.65 L74.65 85.27 L73.87 85.87 L73.09 86.46 L72.28 87.03 L71.47 87.59 L70.64 88.12 L69.81 88.65 L68.95 89.15 L68.09 89.64 L67.22 90.11 L66.33 90.56 L65.43 91.00 L64.53 91.42 L63.61 91.82 L62.68 92.20 L61.74 92.56 L60.79 92.90 L59.84 93.23 L58.87 93.53 L57.89 93.81 L56.91 94.07 L55.92 94.32 L54.92 94.53 L53.92 94.73 L52.91 94.91 L51.89 95.06 L50.87 95.19 L49.84 95.30 L48.81 95.38 L47.78 95.44 Z" fill="#000"/><path d="M-18.00 79.73 L-16.50 79.18 L-15.00 78.64 L-13.50 78.10 L-12.00 77.57 L-10.50 77.04 L-9.00 76.52 L-7.50 76.00 L-6.00 75.48 L-4.50 74.97 L-3.00 74.46 L-1.50 73.96 L0.00 73.46 L1.50 72.96 L3.00 72.47 L4.50 71.98 L6.00 71.49 L7.50 71.02 L9.00 70.54 L10.50 70.07 L12.00 69.60 L13.50 69.14 L15.00 68.68 L16.50 68.22 L18.00 67.77 L19.50 67.32 L21.00 66.88 L22.50 66.44 L24.00 66.01 L25.50 65.57 L27.00 65.15 L28.50 64.72" stroke="#000" stroke-width="9" fill="none" stroke-linecap="round"/></mask>
 <mask id="cw-cdraw" maskUnits="userSpaceOnUse" x="-60" y="-60" width="320" height="320"><path id="cw-drawp" d="M77.43 19.53 A41 41 0 1 0 82.31 75.24" pathLength="1" stroke="#fff" stroke-width="38" fill="none" stroke-linecap="butt"/></mask>
 <mask id="cw-wipe" maskUnits="userSpaceOnUse" x="90" y="-60" width="493" height="260"><rect id="cw-wiper" x="139" y="-40" width="320" height="200" fill="#fff"/></mask>
 <clipPath id="cw-cu"><path d="M141.00 39.35 L144.00 39.12 L147.00 38.88 L150.00 38.65 L153.00 38.43 L156.00 38.20 L159.00 37.98 L162.00 37.76 L165.00 37.54 L168.00 37.32 L171.00 37.11 L174.00 36.90 L177.00 36.69 L180.00 36.48 L183.00 36.28 L186.00 36.08 L189.00 35.88 L192.00 35.68 L195.00 35.48 L198.00 35.29 L201.00 35.10 L204.00 34.91 L207.00 34.73 L210.00 34.55 L213.00 34.37 L216.00 34.19 L219.00 34.01 L222.00 33.84 L225.00 33.67 L228.00 33.50 L231.00 33.33 L234.00 33.17 L237.00 33.01 L240.00 32.85 L243.00 32.69 L246.00 32.54 L249.00 32.39 L252.00 32.24 L255.00 32.09 L258.00 31.94 L261.00 31.80 L264.00 31.66 L267.00 31.52 L270.00 31.39 L273.00 31.25 L276.00 31.12 L279.00 31.00 L282.00 30.87 L285.00 30.75 L288.00 30.62 L291.00 30.51 L294.00 30.39 L297.00 30.28 L300.00 30.16 L303.00 30.05 L306.00 29.95 L309.00 29.84 L312.00 29.74 L315.00 29.64 L318.00 29.54 L321.00 29.45 L324.00 29.35 L327.00 29.26 L330.00 29.18 L333.00 29.09 L336.00 29.01 L339.00 28.93 L342.00 28.85 L345.00 28.77 L348.00 28.70 L351.00 28.63 L354.00 28.56 L357.00 28.49 L360.00 28.43 L363.00 28.36 L366.00 28.30 L369.00 28.25 L372.00 28.19 L375.00 28.14 L378.00 28.09 L381.00 28.04 L384.00 28.00 L387.00 27.95 L390.00 27.91 L393.00 27.87 L396.00 27.84 L399.00 27.81 L402.00 27.77 L405.00 27.75 L408.00 27.72 L411.00 27.69 L414.00 27.67 L417.00 27.65 L420.00 27.64 L423.00 27.62 L426.00 27.61 L429.00 27.60 L432.00 27.59 L435.00 27.59 L438.00 27.58 L441.00 27.58 L444.00 27.59 L447.00 27.59 L450.00 27.60 L453.00 27.61 L456.00 27.62 L459.00 27.63 L462.00 27.65 L465.00 27.67 L468.00 27.69 L471.00 27.71 L471 -300 L141 -300 Z"/></clipPath><clipPath id="cw-cl"><path d="M141.00 49.85 L144.00 49.62 L147.00 49.38 L150.00 49.15 L153.00 48.93 L156.00 48.70 L159.00 48.48 L162.00 48.26 L165.00 48.04 L168.00 47.82 L171.00 47.61 L174.00 47.40 L177.00 47.19 L180.00 46.98 L183.00 46.78 L186.00 46.58 L189.00 46.38 L192.00 46.18 L195.00 45.98 L198.00 45.79 L201.00 45.60 L204.00 45.41 L207.00 45.23 L210.00 45.05 L213.00 44.87 L216.00 44.69 L219.00 44.51 L222.00 44.34 L225.00 44.17 L228.00 44.00 L231.00 43.83 L234.00 43.67 L237.00 43.51 L240.00 43.35 L243.00 43.19 L246.00 43.04 L249.00 42.89 L252.00 42.74 L255.00 42.59 L258.00 42.44 L261.00 42.30 L264.00 42.16 L267.00 42.02 L270.00 41.89 L273.00 41.75 L276.00 41.62 L279.00 41.50 L282.00 41.37 L285.00 41.25 L288.00 41.12 L291.00 41.01 L294.00 40.89 L297.00 40.78 L300.00 40.66 L303.00 40.55 L306.00 40.45 L309.00 40.34 L312.00 40.24 L315.00 40.14 L318.00 40.04 L321.00 39.95 L324.00 39.85 L327.00 39.76 L330.00 39.68 L333.00 39.59 L336.00 39.51 L339.00 39.43 L342.00 39.35 L345.00 39.27 L348.00 39.20 L351.00 39.13 L354.00 39.06 L357.00 38.99 L360.00 38.93 L363.00 38.86 L366.00 38.80 L369.00 38.75 L372.00 38.69 L375.00 38.64 L378.00 38.59 L381.00 38.54 L384.00 38.50 L387.00 38.45 L390.00 38.41 L393.00 38.37 L396.00 38.34 L399.00 38.31 L402.00 38.27 L405.00 38.25 L408.00 38.22 L411.00 38.19 L414.00 38.17 L417.00 38.15 L420.00 38.14 L423.00 38.12 L426.00 38.11 L429.00 38.10 L432.00 38.09 L435.00 38.09 L438.00 38.08 L441.00 38.08 L444.00 38.09 L447.00 38.09 L450.00 38.10 L453.00 38.11 L456.00 38.12 L459.00 38.13 L462.00 38.15 L465.00 38.17 L468.00 38.19 L471.00 38.21 L471 400 L141 400 Z"/></clipPath>
</defs>
<filter id="cw-ink" x="-1" y="-1" width="3" height="3"><feGaussianBlur stdDeviation="1.1"/></filter><circle id="cw-dot" cx="77.43" cy="19.53" r="7" fill="#FF2D3D" filter="url(#cw-ink)"/>
<g mask="url(#cw-cdraw)"><path id="cpath" d="M82.33 14.10 L81.59 13.18 L80.84 12.27 L80.06 11.37 L79.26 10.49 L78.43 9.62 L77.58 8.77 L76.71 7.92 L75.82 7.10 L74.90 6.29 L73.96 5.50 L72.92 4.89 L71.86 4.30 L70.78 3.73 L69.70 3.19 L68.59 2.68 L67.47 2.20 L66.34 1.75 L65.20 1.32 L64.04 0.93 L62.88 0.55 L61.71 0.19 L60.53 -0.15 L59.35 -0.47 L58.15 -0.77 L56.95 -1.05 L55.74 -1.29 L54.52 -1.51 L53.29 -1.70 L52.06 -1.86 L50.82 -1.99 L49.57 -2.08 L48.33 -2.14 L47.07 -2.16 L45.82 -2.14 L44.57 -2.08 L43.32 -1.99 L42.08 -1.84 L40.84 -1.66 L39.60 -1.43 L38.38 -1.15 L37.16 -0.84 L35.96 -0.50 L34.76 -0.12 L33.58 0.30 L32.41 0.75 L31.26 1.22 L30.11 1.72 L28.98 2.25 L27.86 2.80 L26.75 3.37 L25.66 3.96 L24.57 4.57 L23.50 5.20 L22.43 5.84 L21.37 6.50 L20.33 7.18 L19.30 7.88 L18.29 8.61 L17.30 9.37 L16.32 10.15 L15.36 10.95 L14.43 11.77 L13.51 12.62 L12.61 13.49 L11.74 14.38 L10.89 15.30 L10.06 16.23 L9.25 17.19 L8.47 18.17 L7.71 19.16 L6.98 20.18 L6.28 21.21 L5.60 22.26 L4.94 23.33 L4.31 24.42 L3.71 25.51 L3.13 26.62 L2.58 27.75 L2.06 28.88 L1.56 30.03 L1.09 31.20 L0.65 32.37 L0.24 33.55 L-0.15 34.75 L-0.50 35.95 L-0.82 37.16 L-1.11 38.38 L-1.37 39.60 L-1.59 40.84 L-1.79 42.08 L-1.95 43.32 L-2.07 44.56 L-2.15 45.81 L-2.18 47.06 L-2.18 48.31 L-2.14 49.56 L-2.06 50.81 L-1.94 52.05 L-1.80 53.29 L-1.62 54.52 L-1.41 55.74 L-1.17 56.95 L-0.91 58.16 L-0.62 59.36 L-0.31 60.56 L0.03 61.74 L0.38 62.92 L0.75 64.08 L1.14 65.25 L1.55 66.40 L1.97 67.55 L2.41 68.69 L2.87 69.82 L3.36 70.94 L3.87 72.05 L4.40 73.15 L4.95 74.24 L5.54 75.32 L6.14 76.38 L6.78 77.43 L7.44 78.46 L8.13 79.47 L8.84 80.46 L9.59 81.43 L10.37 82.38 L11.17 83.31 L12.00 84.20 L12.86 85.07 L13.74 85.92 L14.63 86.75 L15.54 87.56 L16.47 88.35 L17.42 89.12 L18.38 89.86 L19.36 90.59 L20.36 91.28 L21.37 91.96 L22.39 92.61 L23.44 93.23 L24.49 93.83 L25.59 94.36 L26.70 94.84 L27.82 95.29 L28.96 95.70 L30.11 96.08 L31.26 96.43 L32.42 96.74 L33.58 97.03 L34.75 97.30 L35.92 97.53 L37.08 97.78 L38.24 98.01 L39.41 98.20 L40.58 98.36 L41.75 98.50 L42.93 98.60 L44.10 98.68 L45.27 98.72 L46.45 98.73 L47.62 98.71 L48.79 98.65 L49.95 98.57 L51.11 98.45 L52.26 98.29 L53.40 98.08 L54.54 97.83 L55.66 97.53 L56.77 97.19 L57.86 96.81 L58.93 96.40 L59.99 95.95 L61.03 95.47 L62.06 94.97 L63.06 94.44 L64.05 93.90 L65.02 93.33 L65.98 92.76 L66.92 92.17 L67.84 91.57 L68.76 90.97 L69.66 90.36 L70.55 89.75 L71.44 89.14 L72.30 88.51 L73.15 87.86 L73.99 87.20 L74.81 86.52 L75.61 85.83 L76.40 85.12 L77.16 84.39 L77.91 83.65 L78.63 82.89 L79.34 82.11 L80.02 81.32 L80.67 80.51 L81.31 79.69 L81.92 78.85 L82.50 77.99 L83.05 77.12 L83.58 76.24 L80.90 74.14 L80.20 74.78 L79.49 75.40 L78.76 76.00 L78.02 76.57 L77.27 77.13 L76.51 77.66 L75.74 78.18 L74.96 78.67 L74.17 79.14 L73.37 79.59 L72.57 80.02 L71.75 80.43 L70.94 80.82 L70.12 81.19 L69.29 81.54 L68.46 81.87 L67.62 82.18 L66.79 82.47 L65.95 82.74 L65.11 82.99 L64.26 83.23 L63.42 83.44 L62.57 83.63 L61.72 83.80 L60.87 83.95 L60.02 84.09 L59.17 84.20 L58.32 84.29 L57.47 84.36 L56.63 84.41 L55.78 84.44 L54.94 84.45 L54.10 84.45 L53.27 84.42 L52.43 84.37 L51.61 84.30 L50.78 84.21 L49.96 84.11 L49.15 83.99 L48.34 83.85 L47.54 83.70 L46.75 83.53 L45.96 83.34 L45.18 83.14 L44.40 82.92 L43.63 82.69 L42.87 82.44 L42.12 82.17 L41.38 81.89 L40.64 81.59 L39.93 81.23 L39.23 80.86 L38.54 80.47 L37.87 80.06 L37.20 79.65 L36.55 79.22 L35.90 78.79 L35.27 78.34 L34.64 77.90 L34.02 77.45 L33.39 77.03 L32.77 76.60 L32.16 76.15 L31.56 75.69 L30.97 75.21 L30.39 74.72 L29.83 74.22 L29.28 73.70 L28.74 73.18 L28.22 72.63 L27.71 72.08 L27.22 71.51 L26.74 70.93 L26.29 70.34 L25.86 69.73 L25.45 69.10 L25.06 68.46 L24.69 67.81 L24.35 67.15 L24.02 66.48 L23.72 65.81 L23.43 65.13 L23.16 64.45 L22.90 63.76 L22.66 63.07 L22.43 62.38 L22.21 61.69 L22.00 61.00 L21.80 60.30 L21.61 59.61 L21.42 58.92 L21.25 58.22 L21.08 57.53 L20.94 56.83 L20.80 56.13 L20.68 55.42 L20.58 54.72 L20.49 54.01 L20.42 53.30 L20.36 52.59 L20.32 51.88 L20.30 51.17 L20.29 50.46 L20.30 49.75 L20.33 49.04 L20.37 48.33 L20.44 47.63 L20.51 46.92 L20.61 46.22 L20.73 45.52 L20.87 44.83 L21.03 44.14 L21.21 43.45 L21.42 42.78 L21.64 42.11 L21.88 41.45 L22.13 40.79 L22.40 40.14 L22.69 39.50 L22.99 38.87 L23.30 38.24 L23.62 37.62 L23.95 37.01 L24.29 36.40 L24.64 35.80 L25.00 35.20 L25.36 34.61 L25.74 34.03 L26.12 33.45 L26.51 32.87 L26.92 32.31 L27.34 31.75 L27.77 31.20 L28.21 30.66 L28.66 30.13 L29.12 29.61 L29.60 29.10 L30.08 28.60 L30.58 28.11 L31.10 27.63 L31.62 27.16 L32.16 26.71 L32.70 26.27 L33.26 25.85 L33.83 25.43 L34.41 25.04 L35.00 24.64 L35.59 24.25 L36.18 23.87 L36.78 23.49 L37.39 23.12 L38.01 22.76 L38.63 22.41 L39.27 22.07 L39.91 21.74 L40.56 21.43 L41.22 21.13 L41.90 20.86 L42.58 20.60 L43.27 20.36 L43.96 20.15 L44.67 19.95 L45.38 19.79 L46.10 19.65 L46.82 19.53 L47.55 19.43 L48.28 19.34 L49.01 19.27 L49.75 19.22 L50.48 19.19 L51.22 19.17 L51.96 19.17 L52.70 19.18 L53.44 19.22 L54.18 19.27 L54.92 19.33 L55.66 19.42 L56.40 19.52 L57.14 19.64 L57.87 19.78 L58.60 19.93 L59.33 20.11 L60.06 20.30 L60.78 20.51 L61.50 20.74 L62.21 20.99 L62.91 21.26 L63.60 21.55 L64.29 21.86 L64.98 22.19 L65.74 22.38 L66.49 22.59 L67.25 22.83 L68.00 23.09 L68.75 23.37 L69.50 23.66 L70.25 23.98 L70.99 24.32 L71.72 24.68 L72.46 25.06 Z" fill="#FF2D3D" mask="url(#cw-cm)"/></g>
<g mask="url(#cw-wipe)">
 <g id="cw-whole"><path d="M165.00 0.00 L213.00 0.00 L229.00 16.00 L229.00 44.00 L217.00 56.00 L231.00 100.00 L209.00 100.00 L198.00 62.00 L173.00 62.00 L173.00 100.00 L153.00 100.00 L153.00 12.00 Z M173.00 20.00 L203.00 20.00 L209.00 26.00 L209.00 36.00 L203.00 42.00 L173.00 42.00 Z M254.00 0.00 L306.00 0.00 L306.00 20.00 L262.00 20.00 L262.00 40.00 L298.00 40.00 L298.00 60.00 L262.00 60.00 L262.00 80.00 L306.00 80.00 L306.00 100.00 L254.00 100.00 L242.00 88.00 L242.00 12.00 Z M317.00 0.00 L338.00 0.00 L349.00 64.00 L363.00 0.00 L387.00 0.00 L401.00 64.00 L412.00 0.00 L433.00 0.00 L414.00 100.00 L392.00 100.00 L375.00 34.00 L358.00 100.00 L336.00 100.00 Z" fill="#F2F5FF" fill-rule="evenodd"/></g>
 <g id="cw-lo" clip-path="url(#cw-cl)"><path d="M165.00 0.00 L213.00 0.00 L229.00 16.00 L229.00 44.00 L217.00 56.00 L231.00 100.00 L209.00 100.00 L198.00 62.00 L173.00 62.00 L173.00 100.00 L153.00 100.00 L153.00 12.00 Z M173.00 20.00 L203.00 20.00 L209.00 26.00 L209.00 36.00 L203.00 42.00 L173.00 42.00 Z M254.00 0.00 L306.00 0.00 L306.00 20.00 L262.00 20.00 L262.00 40.00 L298.00 40.00 L298.00 60.00 L262.00 60.00 L262.00 80.00 L306.00 80.00 L306.00 100.00 L254.00 100.00 L242.00 88.00 L242.00 12.00 Z M317.00 0.00 L338.00 0.00 L349.00 64.00 L363.00 0.00 L387.00 0.00 L401.00 64.00 L412.00 0.00 L433.00 0.00 L414.00 100.00 L392.00 100.00 L375.00 34.00 L358.00 100.00 L336.00 100.00 Z" fill="#F2F5FF" fill-rule="evenodd"/></g>
 <g id="cw-upw"><g id="cw-up" clip-path="url(#cw-cu)"><path d="M165.00 0.00 L213.00 0.00 L229.00 16.00 L229.00 44.00 L217.00 56.00 L231.00 100.00 L209.00 100.00 L198.00 62.00 L173.00 62.00 L173.00 100.00 L153.00 100.00 L153.00 12.00 Z M173.00 20.00 L203.00 20.00 L209.00 26.00 L209.00 36.00 L203.00 42.00 L173.00 42.00 Z M254.00 0.00 L306.00 0.00 L306.00 20.00 L262.00 20.00 L262.00 40.00 L298.00 40.00 L298.00 60.00 L262.00 60.00 L262.00 80.00 L306.00 80.00 L306.00 100.00 L254.00 100.00 L242.00 88.00 L242.00 12.00 Z M317.00 0.00 L338.00 0.00 L349.00 64.00 L363.00 0.00 L387.00 0.00 L401.00 64.00 L412.00 0.00 L433.00 0.00 L414.00 100.00 L392.00 100.00 L375.00 34.00 L358.00 100.00 L336.00 100.00 Z" fill="#F2F5FF" fill-rule="evenodd"/></g></g>
</g>
<path id="cw-flash" d="M142.00 44.52 L146.00 44.21 L150.00 43.90 L154.00 43.60 L158.00 43.30 L162.00 43.01 L166.00 42.72 L170.00 42.43 L174.00 42.15 L178.00 41.87 L182.00 41.60 L186.00 41.33 L190.00 41.06 L194.00 40.80 L198.00 40.54 L202.00 40.29 L206.00 40.04 L210.00 39.80 L214.00 39.56 L218.00 39.32 L222.00 39.09 L226.00 38.86 L230.00 38.64 L234.00 38.42 L238.00 38.20 L242.00 37.99 L246.00 37.79 L250.00 37.59 L254.00 37.39 L258.00 37.19 L262.00 37.00 L266.00 36.82 L270.00 36.64 L274.00 36.46 L278.00 36.29 L282.00 36.12 L286.00 35.96 L290.00 35.80 L294.00 35.64 L298.00 35.49 L302.00 35.34 L306.00 35.20 L310.00 35.06 L314.00 34.92 L318.00 34.79 L322.00 34.67 L326.00 34.54 L330.00 34.43 L334.00 34.31 L338.00 34.20 L342.00 34.10 L346.00 34.00 L350.00 33.90 L354.00 33.81 L358.00 33.72 L362.00 33.63 L366.00 33.55 L370.00 33.48 L374.00 33.41 L378.00 33.34 L382.00 33.28 L386.00 33.22 L390.00 33.16 L394.00 33.11 L398.00 33.07 L402.00 33.02 L406.00 32.99 L410.00 32.95 L414.00 32.92 L418.00 32.90 L422.00 32.88 L426.00 32.86 L430.00 32.85 L434.00 32.84 L438.00 32.83 L442.00 32.83 L446.00 32.84 L450.00 32.85 L454.00 32.86 L458.00 32.88 L462.00 32.90" pathLength="1" stroke="#FFF6DD" stroke-width="2.2" fill="none" stroke-linecap="round"/>
<g id="cw-kat"><mask id="cw-kA" maskUnits="userSpaceOnUse" x="-80" y="-80" width="800" height="300"><rect x="-80" y="-80" width="800" height="300" fill="#fff"/><path d="M-13.41 78.07 L-11.99 76.03 L-9.61 76.73 L-11.02 78.76 Z" fill="#000"/><path d="M-7.42 75.97 L-5.99 73.94 L-3.62 74.67 L-5.05 76.69 Z" fill="#000"/><path d="M-1.44 73.93 L0.01 71.92 L2.36 72.67 L0.92 74.68 Z" fill="#000"/><path d="M4.55 71.96 L6.01 69.97 L8.35 70.75 L6.89 72.73 Z" fill="#000"/><path d="M10.54 70.06 L12.01 68.08 L14.34 68.88 L12.86 70.85 Z" fill="#000"/><path d="M16.52 68.22 L18.01 66.25 L20.32 67.08 L18.84 69.03 Z" fill="#000"/><path d="M22.51 66.44 L24.01 64.49 L26.31 65.34 L24.81 67.28 Z" fill="#000"/></mask><path d="M-15.31 76.20 L-13.91 75.70 L-12.51 75.20 L-11.10 74.71 L-9.70 74.22 L-8.30 73.73 L-6.90 73.25 L-5.50 72.77 L-4.10 72.30 L-2.69 71.82 L-1.29 71.36 L0.11 70.89 L1.51 70.43 L2.91 69.97 L4.32 69.52 L5.72 69.07 L7.12 68.62 L8.52 68.17 L9.92 67.73 L11.33 67.30 L12.73 66.86 L14.13 66.43 L15.53 66.01 L16.93 65.58 L18.34 65.17 L19.74 64.75 L21.14 64.34 L22.54 63.93 L23.94 63.52 L25.35 63.12 L26.75 62.72 L28.05 67.34 L26.66 67.74 L25.27 68.14 L23.88 68.54 L22.49 68.94 L21.10 69.35 L19.70 69.77 L18.31 70.18 L16.92 70.60 L15.53 71.02 L14.14 71.45 L12.75 71.88 L11.36 72.31 L9.97 72.75 L8.57 73.19 L7.18 73.64 L5.79 74.08 L4.40 74.53 L3.01 74.99 L1.62 75.45 L0.23 75.91 L-1.17 76.37 L-2.56 76.84 L-3.95 77.32 L-5.34 77.79 L-6.73 78.27 L-8.12 78.75 L-9.52 79.24 L-10.91 79.73 L-12.30 80.22 L-13.69 80.72 Z" fill="#F2F5FF" mask="url(#cw-kA)"/><ellipse cx="-14.80" cy="78.57" rx="1.8" ry="2.75" transform="rotate(-19.9 -14.80 78.57)" fill="#F2F5FF"/><ellipse cx="29.00" cy="64.58" rx="1.5" ry="5.6" transform="rotate(-15.6 29.00 64.58)" fill="#F2F5FF"/><path d="M29.79 61.98 L33.05 61.29 L34.15 65.34 L31.01 66.41 Z" fill="#F2F5FF"/><path d="M33.17 61.72 L34.42 61.39 L35.66 61.07 L36.91 60.74 L38.16 60.42 L39.40 60.10 L40.65 59.78 L41.90 59.47 L43.15 59.16 L44.39 58.85 L45.64 58.54 L46.89 58.24 L48.13 57.94 L49.38 57.64 L50.63 57.35 L51.88 57.05 L53.12 56.76 L54.37 56.48 L55.62 56.20 L56.86 55.91 L58.11 55.64 L59.36 55.36 L60.61 55.09 L61.85 54.82 L63.10 54.55 L64.35 54.29 L65.59 54.03 L66.84 53.77 L68.09 53.52 L69.33 53.26 L70.58 53.01 L71.83 52.77 L73.07 52.52 L74.32 52.28 L75.57 52.04 L76.81 51.81 L78.06 51.57 L79.31 51.34 L80.55 51.12 L81.80 50.89 L83.05 50.67 L84.29 50.45 L85.54 50.24 L86.79 50.02 L88.03 49.81 L89.28 49.60 L90.53 49.40 L91.77 49.20 L93.02 49.00 L94.27 48.80 L95.51 48.61 L96.76 48.42 L98.00 48.23 L99.25 48.04 L100.50 47.86 L101.74 47.68 L102.99 47.50 L104.24 47.33 L105.48 47.16 L106.73 46.99 L107.97 46.82 L109.22 46.66 L110.47 46.50 L111.71 46.34 L112.96 46.19 L114.20 46.04 L115.45 45.89 L116.70 45.74 L117.94 45.60 L119.19 45.46 L120.43 45.32 L121.68 45.19 L122.93 45.05 L124.17 44.93 L125.42 44.80 L126.66 44.68 L127.91 44.55 L129.15 44.44 L130.40 44.32 L131.65 44.21 L132.89 44.10 L139.91 43.53 L133.11 46.46 L131.87 46.58 L130.63 46.70 L129.39 46.83 L128.15 46.96 L126.91 47.09 L125.67 47.22 L124.43 47.36 L123.19 47.50 L121.95 47.64 L120.72 47.79 L119.48 47.94 L118.24 48.09 L117.00 48.24 L115.76 48.40 L114.52 48.56 L113.28 48.72 L112.04 48.89 L110.80 49.06 L109.56 49.23 L108.33 49.40 L107.09 49.58 L105.85 49.76 L104.61 49.94 L103.37 50.12 L102.13 50.31 L100.89 50.50 L99.65 50.69 L98.42 50.89 L97.18 51.09 L95.94 51.29 L94.70 51.49 L93.46 51.70 L92.22 51.91 L90.98 52.12 L89.75 52.34 L88.51 52.56 L87.27 52.78 L86.03 53.00 L84.79 53.23 L83.55 53.46 L82.31 53.69 L81.08 53.92 L79.84 54.16 L78.60 54.40 L77.36 54.65 L76.12 54.89 L74.88 55.14 L73.65 55.39 L72.41 55.65 L71.17 55.90 L69.93 56.16 L68.69 56.43 L67.46 56.69 L66.22 56.96 L64.98 57.23 L63.74 57.50 L62.50 57.78 L61.26 58.06 L60.03 58.34 L58.79 58.63 L57.55 58.92 L56.31 59.21 L55.07 59.50 L53.84 59.80 L52.60 60.09 L51.36 60.40 L50.12 60.70 L48.89 61.01 L47.65 61.32 L46.41 61.63 L45.17 61.95 L43.93 62.26 L42.70 62.58 L41.46 62.91 L40.22 63.23 L38.98 63.56 L37.75 63.90 L36.51 64.23 L35.27 64.57 L34.03 64.91 Z" fill="#F2F5FF"/></g>
</svg>`;
const E='cubic-bezier(.65,0,.25,1)', T_WIND=990, T_GLINT=1015, T_SWING=1105, T_CUT=1215, T_BACK=1350, T_SPLIT=1620, T_FLY=1755, T_OPEN=760, FLY_MS=675, T_END=T_FLY+FLY_MS+60;
// Die Zeiten liegen auf dem Achtelschlag der Melodie (135 ms): Der Hieb trifft auf 9, das Schwert wird ab 10 zurückgenommen,
// gleitet in den Kreis und rastet auf 12 ein (das Wort fällt), das Logo fliegt ab 13 und sitzt auf 18.
// Das Schwert im Logo (Angaben in den Einheiten des Logos): Es dreht sich um die Hand am Griff (KAT_HAND, in welcome.css
// als transform-origin), KAT_TIP ist seine Spitze in Ruhe. KAT_BACK ist die Haltung nach dem Ausholen (weit zurück über
// den Kopf, schon größer), KAT_HIT die beim Treffer (über das Wort hinweg, groß), KAT_OUT der weiche Ausschwung danach. KAT_PRE ist die Stelle vor dem
// Kreis, von der aus es in ihn hineingleitet (entlang seiner eigenen Richtung, wie in eine Scheide); danach liegt es in Ruhe.
const KAT_HAND=[6,72], KAT_TIP=[140,44.5], KAT_BACK={deg:-118,s:1.5}, KAT_HIT={deg:24,s:3.15}, KAT_OUT={deg:33,s:3.25}, KAT_PRE='translate(-89.4px,32.3px)';
let AC=null;
// REST ist die Richtung der Klinge in Ruhe, LEN ihre Länge von der Hand aus.
const REST=Math.atan2(KAT_TIP[1]-KAT_HAND[1],KAT_TIP[0]-KAT_HAND[0]), LEN=Math.hypot(KAT_TIP[0]-KAT_HAND[0],KAT_TIP[1]-KAT_HAND[1]);
// Der Ton zum Ablauf (nixny, 25.12.: der Song aus dem Trailer, Fassung „Anlauf und Finale“): welcome.mp3 liegt neben der
// Seite und dauert sieben Sekunden. Sein großer Schlag sitzt 1,215 s nach dem Anfang, dort trifft im Bild das Schwert
// (T_CUT). Das Bild wird dafür nicht langsamer („die animation so nicht langsamer werden, einfach der song läuft während
// das dashboard offen ist langsam aus“): Der Ausklang läuft über der Seite weiter und wird von selbst leise.
// Die Fassungen davor (Melodie aus reinen Tönen, Schwert „Schnitt“ und „Klinge“) sind nicht Teil der App.
// SONG_LEVEL: Der Schlag liegt damit bei 80 % Lautstärke um -15 dB (nixny, 28.12.: „viel zu laut“); am Ende steht kein Kompressor und kein Begrenzer.
const openSound=()=>new (window.AudioContext||window.webkitAudioContext)();
const SONG='welcome.mp3', SONG_LEVEL=.25;
let songFile=null;   // die geladene Datei, einmal je Seite
// song lädt die Datei und macht daraus den Klang für diesen Tonkanal; ohne Datei oder ohne Klang null.
function song(ctx){
  songFile=songFile||fetch(SONG).then(r=>r.ok?r.arrayBuffer():null).catch(()=>null);
  return songFile.then(b=>b?new Promise(ok=>ctx.decodeAudioData(b.slice(0),ok,()=>ok(null))):null).catch(()=>null);
}
// music spielt den Song zum Bild und gibt den Regler zurück (zum Ausblenden beim Überspringen). Ist der Klang beim Start
// des Bildes noch nicht fertig, setzt er an der Stelle ein, an der er jetzt wäre: Der Schlag bleibt auf dem Hieb.
// LEAD: Der Klang kann erst kurz nach dem Aufruf beginnen. Er setzt dann nicht am Anfang der Datei ein, sondern so weit
// darin, wie das Bild schon läuft: Sonst käme der Schlag um genau diese Zeit nach dem Hieb (gemessen: rund 70 ms).
// Die ersten Millisekunden blendet er ein, damit der Einsatz mitten im Klang nicht knackt.
const LEAD=0.06;
function music(volume,ctx,ready){
  const t0=ctx.currentTime+LEAD, level=volume*SONG_LEVEL, out=ctx.createGain(); out.gain.value=level; out.connect(ctx.destination);
  ready.then(buf=>{
    if(!buf||ctx.state==='closed') return;
    const s=ctx.createBufferSource(), late=ctx.currentTime-t0; s.buffer=buf; s.connect(out);
    const at=Math.max(t0,ctx.currentTime), from=LEAD+Math.max(0,late);
    if(from>=buf.duration) return;
    out.gain.setValueAtTime(0,at); out.gain.linearRampToValueAtTime(level,at+0.012);
    s.start(at,from);
  });
  return out;
}
function crewWelcome(o){
  o=Object.assign({sound:false,volume:1,target:'.brand img, .abrand img, .wizart img',skipText:'Klick oder Taste überspringt',onDone:null},o||{});
  const html=document.documentElement;
  const done=()=>{ html.classList.remove('cw-wait'); if(o.onDone) try{o.onDone()}catch(e){} };
  if(matchMedia('(prefers-reduced-motion: reduce)').matches) return done();
  const root=document.createElement('div'); root.id='cw-root';
  root.innerHTML='<div id="cw-veil"></div><div id="cw-pa" class="cw-half"><i></i></div><div id="cw-pb" class="cw-half"><i></i></div><div id="cw-red"></div><canvas id="cw-arc" width="400" height="400"></canvas><div id="cw-intro"><div id="cw-stage">'+SVG+'</div></div><div id="cw-ghost"></div><div id="cw-slash"></div><div id="cw-mark"><i></i><i></i><i></i><i></i></div>'+'<b class="cw-pt"></b>'.repeat(26)+'<div id="cw-glint"></div><div id="cw-skip"></div>';
  document.body.appendChild(root);
  root.querySelector('#cw-skip').textContent=o.skipText;
  const $=id=>root.querySelector('#cw-'+id), stage=$('stage'), logo=$('logo'), veil=$('veil'), pa=$('pa'), pb=$('pb'), slash=$('slash'), ghost=$('ghost'), red=$('red'), arc=$('arc'), mark=$('mark'), glintEl=$('glint'), kat=$('kat');
  // Das echte Logo bleibt per Klasse verborgen, auch wenn die Seite es währenddessen neu zeichnet (Regel in welcome.css)
  html.classList.add('cw-on'); html.classList.remove('cw-wait');   // ab hier deckt der eigene Vorhang
  const parts=[], timers=[]; let finished=false, L=null;
  // Der Treffer wie im Spiel (Wunsch von nixny): Das Wort blinkt einmal rot (hit, eine Kopie der Buchstaben), weiße
  // Splitter fliegen weg, ein Hitmarker steht kurz am Wort. arc ist der Schweif des Schwungs: eine weiche Sichel, die
  // sich mit dem Schwert dreht. Alles nur transform und opacity, kein Weichzeichner, damit es flüssig läuft.
  const hit=$('whole').cloneNode(true); hit.id='cw-hit'; hit.querySelectorAll('[id]').forEach(x=>x.removeAttribute('id')); $('whole').after(hit);
  const trail=[0,1,2].map(()=>{ const g=kat.cloneNode(true); g.removeAttribute('id'); g.setAttribute('class','cw-kg'); g.querySelectorAll('mask').forEach(m=>m.remove()); g.querySelectorAll('[id]').forEach(x=>x.removeAttribute('id')); kat.before(g); return g; });   // Bewegungsunschärfe: drei blasse Kopien dicht hinter der Klinge
  const put=(el,v)=>{ for(const k in v) el.style.setProperty(k,v[k]); };
  // Der Schweif wird einmal vorab Punkt für Punkt gezeichnet (vorn weiß, hinten rot und durchsichtig, außen am hellsten)
  // und danach nur noch als Bild gedreht. Als CSS-Verlauf mit Maske musste ihn die Grafikkarte beim ersten Schwung erst
  // übersetzen: 0,3 s Halt beim allerersten Start.
  (function(){ const c=arc.getContext('2d',{willReadFrequently:true}), N=400, R=N/2, W=1.64, im=c.createImageData(N,N), px=im.data, st=(a,b,x)=>{ x=Math.min(1,Math.max(0,(x-a)/(b-a))); return x*x*(3-2*x); };
    for(let y=0,p=0;y<N;y++) for(let x=0;x<N;x++,p+=4){
      const dx=x+.5-R, dy=y+.5-R, r=Math.hypot(dx,dy)/R; if(r>1) continue;
      let w=REST-Math.atan2(dy,dx); if(w<-.04) w+=2*Math.PI; if(w>W) continue;            // w: Winkel hinter der Klinge
      const k=1-Math.max(0,w)/W, heat=st(.35,.95,k), o=Math.pow(k,1.7)*(w<0?1+w/.04:1)*(.24*st(.44,.7,r)+.76*st(.6,.91,r))*(1-st(.95,1,r));
      px[p]=255; px[p+1]=45+210*heat; px[p+2]=61+194*heat; px[p+3]=255*o; }
    c.putImageData(im,0,0); })();
  // line: die Linie des Hiebs auf dem Bildschirm, von der Spitze der Klinge (a) durch das Wort bis an sein Ende (b),
  // im Logo: #cw-flash. y(x) ist ihre Höhe an einer Stelle, deg ihre Neigung, lw die Breite des Logos.
  function line(){
    const f=$('flash'), m=logo.getScreenCTM(), a=f.getPointAtLength(0).matrixTransform(m), b=f.getPointAtLength(f.getTotalLength()).matrixTransform(m);
    const k=(b.y-a.y)/(b.x-a.x), ang=Math.atan(k), lw=logo.getBoundingClientRect().width;
    return {a, b, k, lw, unit:lw/logo.viewBox.baseVal.width, y:x=>a.y+(x-a.x)*k, cos:Math.cos(ang), sin:Math.sin(ang), deg:'rotate('+ang+'rad)'};
  }
  // wind: das Schwert erscheint, weit über den Kopf ausgeholt (es war bis jetzt nicht im Bild), und kommt dabei näher.
  // Im schmalen Fenster holt es nur so weit aus, dass die Spitze im Bild bleibt.
  const pose=p=>'rotate('+p.deg+'deg) scale('+p.s+')';
  let back0=KAT_BACK, BACK='', hand=null, unit=1;
  function wind(){
    const m=logo.getScreenCTM(); hand=new DOMPoint(KAT_HAND[0],KAT_HAND[1]).matrixTransform(m); unit=m.a;
    const reach=-Math.cos(REST+KAT_BACK.deg*Math.PI/180)*LEN*unit;
    back0={deg:KAT_BACK.deg,s:Math.min(KAT_BACK.s,Math.max(.7,(hand.x-30)/reach))}; BACK=pose(back0);
    parts.push(kat.animate([{transform:pose({deg:back0.deg+26,s:back0.s*0.82}),opacity:0},{opacity:1,offset:.45},{transform:BACK,opacity:1}],{duration:T_SWING-T_WIND,easing:'cubic-bezier(.2,.7,.2,1)',fill:'forwards'}));
  }
  // glint: die Spitze blitzt auf, dort, wo das Ausholen sie hinführt: ein vierstrahliger Stern, der sich dreht. Er ist
  // weg, wenn das Schwert losschwingt.
  function glint(){
    const r=REST+back0.deg*Math.PI/180, d=LEN*back0.s*unit;
    put(glintEl,{left:(hand.x+d*Math.cos(r))+'px',top:(hand.y+d*Math.sin(r))+'px'});
    parts.push(glintEl.animate([{transform:'rotate(0deg) scale(0)',opacity:1,easing:'cubic-bezier(.2,.8,.2,1)'},{transform:'rotate(40deg) scale(1)',opacity:1,offset:.4,easing:'ease-in'},
      {transform:'rotate(80deg) scale(0)',opacity:1}],{duration:T_SWING-T_GLINT+8,fill:'forwards'}));
  }
  // swing: der Schwung. Von oben im Bogen über das Wort, immer schneller und immer größer. Der Schweif dreht sich mit
  // denselben Werten mit, wird auf dem Weg heller und verfliegt nach dem Treffer.
  const EASE='cubic-bezier(.5,0,.8,.65)';
  function swing(){
    const d=T_CUT-T_SWING, r=LEN*unit;
    put(arc,{left:(hand.x-r)+'px',top:(hand.y-r)+'px',width:2*r+'px',height:2*r+'px'});
    parts.push(kat.animate([{transform:BACK,easing:EASE},{transform:pose(KAT_HIT)}],{duration:d,fill:'forwards'}));
    parts.push(arc.animate([{transform:BACK,easing:EASE},{transform:pose(KAT_HIT)}],{duration:d,fill:'forwards'}));
    trail.forEach((g,i)=>parts.push(g.animate([{transform:BACK,opacity:0,easing:EASE},{transform:pose({deg:KAT_HIT.deg-3.2*(i+1),s:KAT_HIT.s}),opacity:.5-.14*i,offset:d/(d+70)},{transform:pose({deg:KAT_OUT.deg,s:KAT_OUT.s}),opacity:0}],{duration:d+70,fill:'forwards'})));
    parts.push(arc.animate([{opacity:0},{opacity:1,offset:.5,easing:'ease-out'},{opacity:0}],{duration:d+110,fill:'forwards'}));
  }
  // cut: der Treffer. Alles auf einen Schlag: Das Wort blinkt rot, das Fenster leuchtet am Rand rot auf (einmal, kein
  // Flackern), der Hitmarker springt an, Splitter fliegen, das ganze Bild bebt nach. Das Schwert schwingt weich aus.
  function cut(){
    L=line();                                   // einmal messen, bevor das Bild bebt
    parts.push(kat.animate([{transform:pose(KAT_HIT),easing:'cubic-bezier(.1,.7,.3,1)'},{transform:pose(KAT_OUT)}],{duration:T_BACK-T_CUT,fill:'forwards'}));
    parts.push(arc.animate([{transform:pose(KAT_HIT),easing:'cubic-bezier(.1,.7,.3,1)'},{transform:pose(KAT_OUT)}],{duration:T_BACK-T_CUT,fill:'forwards'}));
    const x0=L.a.x-L.lw*0.2, x1=L.b.x+L.lw*0.24, len=(x1-x0)/L.cos, mid={x:(L.a.x+L.b.x)/2, y:(L.a.y+L.b.y)/2};
    put(slash,{left:x0+'px',top:(L.y(x0)-3.5)+'px',width:len+'px'});
    put(ghost,{left:x0+'px',top:(L.y(x0)-9)+'px',width:len+'px'});
    parts.push(slash.animate([{transform:L.deg+' scale(0,1)',opacity:1,easing:'cubic-bezier(.1,.9,.2,1)'},{transform:L.deg+' scale(1,1)',opacity:1,offset:.14},
      {transform:L.deg+' scale(1,.9)',opacity:1,offset:.4,easing:'ease-in'},{transform:L.deg+' scale(1,.04)',opacity:0}],{duration:360,fill:'forwards'}));
    parts.push(ghost.animate([{transform:L.deg+' scale(0,.6)',opacity:.7,easing:'cubic-bezier(.1,.9,.2,1)'},{transform:L.deg+' scale(1,1)',opacity:.6,offset:.1},
      {transform:L.deg+' scale(1.03,1.5)',opacity:0}],{duration:520,fill:'forwards'}));
    parts.push(hit.animate([{opacity:1},{opacity:1,offset:.3,easing:'ease-out'},{opacity:0}],{duration:250,fill:'forwards'}));
    parts.push(red.animate([{opacity:1},{opacity:.9,offset:.14,easing:'cubic-bezier(.2,.6,.4,1)'},{opacity:0}],{duration:290,fill:'forwards'}));
    // Hitmarker: vier Striche um die Mitte des Worts, springt groß an, sitzt, verschwindet
    put(mark,{left:mid.x+'px',top:mid.y+'px','--u':L.unit});
    parts.push(mark.animate([{transform:'scale(1.55)',opacity:0,easing:'cubic-bezier(.1,.8,.2,1)'},{transform:'scale(1)',opacity:1,offset:.22},{transform:'scale(1)',opacity:1,offset:.6,easing:'ease-in'},{transform:'scale(.86)',opacity:0}],{duration:205,fill:'forwards'}));
    // Splitter: weiß, starten auf der Schnittlinie, fliegen nach beiden Seiten weg, werden langsam und sinken leicht
    root.querySelectorAll('.cw-pt').forEach((el,i,all)=>{
      const n=all.length, f=(i+.5)/n, z=k=>{ const s=Math.sin((i+1)*k)*43758.5453; return s-Math.floor(s); };   // fester „Zufall“, jeder Start sieht gleich aus
      const x=L.a.x+(L.b.x-L.a.x)*(f*.96+z(12.9)*.04), up=i%2?1:-1, far=(56+150*z(78.2)*z(78.2))*Math.max(.8,L.unit), a=(.35+.95*z(37.7))*up, w=3+5*z(4.1), h=i%3?w:2, turn=(z(9.3)-.5)*540;
      const dx=Math.cos(a)*far, dy=Math.sin(a)*far, fall=10+34*z(5.5);
      put(el,{left:x+'px',top:L.y(x)+'px',width:(i%3?w:w*2.6)+'px',height:h+'px'});
      parts.push(el.animate([{transform:'translate(0,0) rotate(0deg) scale(1.2)',opacity:1,easing:'cubic-bezier(.08,.7,.3,1)'},
        {transform:`translate(${dx*.86}px,${dy*.86}px) rotate(${turn*.7}deg) scale(1)`,opacity:.95,offset:.5,easing:'cubic-bezier(.4,0,.9,.7)'},
        {transform:`translate(${dx}px,${dy+fall}px) rotate(${turn}deg) scale(.2)`,opacity:0}],{duration:520+420*z(21.7),delay:Math.round(14*z(3.3)),fill:'forwards'}));
    });
    // Erschütterung: ein Stoß in Richtung des Hiebs, der schnell ausklingt (der Vorhang ragt über den Rand hinaus)
    const kf=[{transform:'none'}], N=9;
    for(let i=1;i<N;i++){ const amp=13*Math.exp(-.42*(i-1))*(i%2?1:-1); kf.push({transform:`translate(${(amp*L.cos).toFixed(2)}px,${(amp*.62*(i%3?1:-1)).toFixed(2)}px) rotate(${(amp*.028).toFixed(3)}deg)`}); }
    kf.push({transform:'none'});
    parts.push(root.animate(kf,{duration:330,easing:'linear'}));
  }
  // back: Das Schwert wird aus dem Ausschwung zurückgenommen und gleitet in den Kreis wie in eine Scheide, in einem Zug
  // (ohne Halt vor dem Kreis). Es kommt auf dem Schlag an (split).
  function back(){
    parts.push(kat.animate([{transform:pose(KAT_OUT),easing:'cubic-bezier(.45,0,.75,.72)'},{transform:KAT_PRE+' rotate(0deg) scale(1)',offset:.52,easing:'cubic-bezier(.25,.4,.2,1)'},{transform:'translate(0px,0px) rotate(0deg) scale(1)'}],{duration:T_SPLIT-T_BACK,fill:'forwards'}));
    curtain();
  }
  // curtain: Das Schwert hat auch den Vorhang durchtrennt. Während es zurückgleitet, läuft ein feiner Lichtriss vom Wort
  // bis an die Ränder; der Vorhang ist ab hier zwei Hälften, die noch dicht aneinanderliegen.
  let halves=[], W=0;
  function curtain(){
    W=innerWidth; const H=innerHeight, mx=W/2, my=L.y(mx), hw=W*0.8+60, hh=Math.max(my,H-my)+W*0.8*Math.abs(L.sin)+60;
    put(pa,{left:(mx-hw)+'px',top:(my-hh)+'px',width:2*hw+'px',height:hh+'px','transform-origin':'50% 100%',visibility:'visible',transform:L.deg});
    put(pb,{left:(mx-hw)+'px',top:my+'px',width:2*hw+'px',height:hh+'px','transform-origin':'50% 0',visibility:'visible',transform:L.deg});
    veil.remove(); halves=[[pa,-1,hh],[pb,1,hh]];
    halves.forEach(([el])=>parts.push(el.firstChild.animate([{transform:'scaleX(.2)',opacity:0},{transform:'scaleX(1)',opacity:.55}],{duration:T_SPLIT-T_BACK,easing:'cubic-bezier(.4,0,.6,1)',fill:'forwards'})));
  }
  // split: das Schwert rastet ein, und erst jetzt fällt alles auseinander: Die obere Hälfte des Worts rutscht an der
  // Schnittkante ab (Klasse cut, welcome.css), der Vorhang springt einen Spalt auf, hält kurz und gleitet dann an
  // derselben Kante auf, die obere Hälfte nach rechts oben, die untere nach links unten. Dahinter liegt die Seite.
  function split(){
    root.classList.add('cut');
    root.style.pointerEvents='none';   // die Seite ist zu sehen: Ein Klick gehört ab hier ihr, ein Tastendruck auch (skip)
    halves.forEach(([el,dir,hh])=>{ const to=(x,y)=>L.deg+' translate('+x+'px,'+y+'px)';
      parts.push(el.animate([{transform:to(0,0),easing:'cubic-bezier(.1,.8,.3,1)'},{transform:to(-dir*5,dir*5),offset:.13,easing:'cubic-bezier(.62,0,.22,1)'},{transform:to(-dir*W*.1,dir*hh)}],{duration:T_OPEN,fill:'forwards'}));
      parts.push(el.firstChild.animate([{opacity:1},{opacity:1,offset:.5},{opacity:0}],{duration:T_OPEN*.9,fill:'forwards'})); });
    parts.push(stage.animate([{transform:'none'},{transform:'translate(1.6px,-0.6px)',offset:.35},{transform:'none'}],{duration:110,easing:'ease-out'}));
  }
  // fly: das Logo fliegt an seinen Platz in der Seite, das geteilte Wort schließt sich dabei wieder
  function fly(){
    const r=stage.getBoundingClientRect();
    let tr={left:60,top:14,height:36};
    const target=document.querySelector(o.target);   // erst jetzt suchen: die Seite darf beim Aufruf noch leer sein
    if(target){ const t=target.getBoundingClientRect(); if(t.height) tr={left:t.left,top:t.top,height:t.height}; }
    const s=tr.height/r.height;
    parts.push(stage.animate([{transform:'none'},{transform:`translate(${tr.left-r.left}px,${tr.top-r.top}px) scale(${s})`}],{duration:FLY_MS,easing:'cubic-bezier(.6,0,.1,1)',fill:'forwards'}));
    parts.push($('up').animate([{transform:'translate(15px,-0.6px)'},{transform:'none'}],{duration:300,easing:E,fill:'forwards'}));
    const k=$('skip'); if(k) k.remove();
  }
  function end(){
    if(finished) return; finished=true;
    timers.forEach(clearTimeout); removeEventListener('keydown',skip,true);
    html.classList.remove('cw-on');
    root.remove(); done();
  }
  function skip(e){
    if(root.classList.contains('cut')) return end();   // nur noch das Logo fliegt: Der Tastendruck geht an die Seite
    if(e) { e.preventDefault(); e.stopPropagation(); }
    // Der Ton bricht nicht ab, er blendet kurz aus; vor dem Start des Bildes gibt es noch nichts auszublenden.
    if(AC) try{ const c=AC; if(master){ const g=master.gain, t=c.currentTime; g.setValueAtTime(g.value,t); g.linearRampToValueAtTime(0,t+.5); setTimeout(()=>{ if(c.state!=='closed') c.close().catch(()=>{}); },700); } else c.close(); }catch(_){}
    end();
  }
  root.addEventListener('click',skip); addEventListener('keydown',skip,true);
  // begin: Bild und Ton laufen zusammen los. Vorher steht der Vorhang ein paar Bilder lang still: Das Öffnen der
  // Tonausgabe hält die Seite beim ersten Mal rund 0,15 s an, das soll vor dem ersten Tuschepunkt liegen, nicht darin.
  // Die Uhr daneben ist für verdeckte Fenster, in denen requestAnimationFrame nicht läuft.
  let begun=false, wait=0, master=null, ready=null;
  function begin(){
    if(begun||finished) return; begun=true; clearTimeout(wait);
    if(AC) try{ master=music(Math.max(0,Math.min(1,o.volume)),AC,ready); }catch(e){}
    root.classList.add('go');
    timers.push(setTimeout(wind,T_WIND), setTimeout(glint,T_GLINT), setTimeout(swing,T_SWING), setTimeout(cut,T_CUT), setTimeout(back,T_BACK), setTimeout(split,T_SPLIT), setTimeout(fly,T_FLY), setTimeout(end,T_END));
  }
  AC=null;
  // Der Song klingt nach dem Bild noch aus (sieben Sekunden ab dem Start des Bildes), danach wird der Tonkanal
  // geschlossen (offen hielte er die Tonausgabe wach). Geladen wird gleich, damit der Klang zum Start des Bildes da ist.
  if(o.sound){ try{ const c=AC=openSound(); ready=song(c); setTimeout(()=>{ if(c.state!=='closed') c.close().catch(()=>{}); },9000); }catch(e){} }
  wait=setTimeout(begin,600); timers.push(wait);
  let n=0; (function warm(){ if(n++<4) requestAnimationFrame(warm); else begin(); })();
}
window.crewWelcome=crewWelcome;
})();
