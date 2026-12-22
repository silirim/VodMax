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
- **Ovunque la stessa cosa** ("Nel menù impostazioni c'è ancora il modello
  vecchio", 22 dicembre 2026): Impostazioni, profili, registrazioni, canali,
  episodi, Multiview, schermata di avvio della TV LG e pulsanti dell'app
  Android. Il menu delle Impostazioni è un elenco di voci con un'icona, senza
  riquadri, e su una TV sta tutto in una schermata; il titolo della sezione è
  sopra le schede. Righe e scelte con il fuoco diventano bianche; l'anello
  bianco resta dove il bianco coprirebbe l'immagine (locandine, avatar,
  colori) e nei campi di testo. "Chi guarda?" è una pagina, non un riquadro.
  Sul telefono la barra in basso perde la pillola.
- **Stesse proporzioni su tutte le TV**: una LG dà alla pagina 1920 punti, una
  Fire TV o un'Android TV 960 più grandi, e lì tutto era più grande di un
  quarto (nella guida stavano 3 canali e mezzo invece di 6). Su una TV le
  misure seguono la larghezza dello schermo; "Dimensione testo" vale come
  prima.
- **Guida TV**: righe più alte, senza cornici. Su e Giù restano sull'ora in
  cui sei; Su dal primo canale va ad "Adesso"; Indietro da un altro orario
  torna ad adesso, poi esce; P+ e P− scorrono una pagina di canali (nella
  guida sopra il video cambiano canale, come prima); ⏪ e ⏩ cambiano
  giorno. In alto le due frecce attorno all'orario, poi Adesso, Stasera,
  Domani sera, Ieri sera.

Colori, accento, nero OLED ed effetti ridotti non cambiano.

## Non ancora

- La barra dei comandi del lettore Android dei film è quella di serie di
  Media3: l'aspetto si potrà rifare con quello del lettore web.
- Un tema chiaro.
