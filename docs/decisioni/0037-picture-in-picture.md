# 0037 — Finestra piccola sull'app Android (picture in picture)

Stato: **Proposta** (1 novembre 2026: "Su Android non mi dispiacerebbe se ci
fosse il picture in picture"; da approvare dopo la prova su un telefono)

## Il problema

Sul telefono, uscendo dall'app il video si ferma: non si può guardare la
partita o un film mentre si risponde a un messaggio.

## La decisione

- Uscendo dall'app con Home mentre il video va, il video continua in una
  finestra piccola, con Play/Pausa. Con la pausa attiva non si apre nulla;
  il tasto Indietro continua a chiudere il lettore.
- Vale per il lettore nativo (film, episodi, registrazioni, catch-up) e per
  la TV in diretta, dove a rimpicciolirsi è la pagina, che mostra solo il
  video.
- Solo telefoni e tablet, da Android 8: sui televisori Home continua a
  mettere in pausa come prima.
- La TV in diretta (e Multiview) senza finestra piccola, con l'app in
  secondo piano, si ferma e libera la connessione dell'abbonamento; al
  ritorno riapre il canale. Un canale messo in pausa resta com'è, con il
  suo buffer.
- Un nuovo titolo avviato dall'app sostituisce quello nella finestra, dopo
  averne salvato la posizione.
- A fine episodio la finestra aspetta: il prossimo parte riaprendola.

## Non ancora

- Salto avanti e indietro nella finestra piccola.
- Finestra piccola su Android TV e su Multiview.
