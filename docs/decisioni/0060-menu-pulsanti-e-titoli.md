# 0060 — Aspetto: menu senza barra, pulsanti piatti, titoli sottili

Stato: **Approvata** (22 dicembre 2026: "Si", dopo le schermate, per la beta 0.6.26)

## Il problema

("La parte di guida tv ha una navigazione veramente fatta male, anche il
pop up con la barra di avanzamento è proprio brutta, la farei più
trasparente", 22 dicembre 2026.) Del tema "vetro" ([0051](0051-aspetto-vetro-e-caratteri.md)) non convincono
la dimensione, la forma e il contorno dei pulsanti, e le voci del menu
chiuse dentro una barra.

## La decisione

- **Menu**: parole al centro, senza barra attorno; la voce aperta è in
  grassetto. Le icone tornano solo dove il menu non ci sta. "Cerca" è una
  parola che si apre in un campo quando ha il fuoco.
- **Comandi della diretta**: in alto, su un'ombra e non in una barra.
- **Pulsanti**: più piccoli, angoli di 10 px, nessun contorno né riflesso.
  Quello con il fuoco è bianco, il principale ha il colore d'accento: su
  una TV il solo pulsante bianco è quello che OK preme.
- **Titoli** grandi e sottili, sempre scritti: il logo del titolo (TMDB,
  [0052](0052-immagini-sfondi-loghi-badge.md)) resta solo nel salvaschermo.
- **Impaginazione** di Home, Film, Serie e scheda: testo a sinistra,
  immagine in un riquadro a destra (sul telefono sopra il testo). Sulla
  Home la riga "In onda sui tuoi canali" viene subito dopo.

- **Riquadri sul video** (canale, avanzamento, comandi dei film): nessuna
  scatola né contorno, una sfumatura che lascia vedere l'immagine, barra e
  titolo più grandi. I pannelli restanti perdono il contorno.
- **Guida TV**: righe più alte, senza cornici. Su e Giù restano sull'ora in
  cui sei; Su dal primo canale va ad "Adesso"; Indietro da un altro orario
  torna ad adesso, poi esce; P+ e P− scorrono una pagina di canali (nella
  guida sopra il video cambiano canale, come prima); ⏪ e ⏩ cambiano
  giorno. In alto le due frecce attorno all'orario, poi Adesso, Stasera,
  Domani sera, Ieri sera.

Colori, accento, nero OLED ed effetti ridotti non cambiano.

## Non ancora

- Il lettore Android dei film e la schermata di avvio della TV LG hanno
  ancora i pulsanti di prima.
- Un tema chiaro.
