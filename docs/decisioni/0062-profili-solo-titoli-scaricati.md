# 0062 — Profili che vedono solo i titoli scaricati

Stato: **Approvata** (29 dicembre 2026, idea del proprietario: "creare utenti
che possano vedere solo i programmi scaricati. in questo modo non possono
occupare la connessione"; poi "il resto pubblicalo")

## Il problema

Spesso il provider dà una sola connessione. Chiunque in casa, o un ospite,
può aprire un canale o un film e prenderla, anche con "Prendi il controllo".

## La decisione

- Nel profilo c'è l'interruttore **"Solo titoli scaricati"**. Non è un quarto
  tipo: vale per un profilo Normale o Bambini. Un amministratore vede sempre
  tutto.
- Il profilo vede e guarda ciò che sta **sul disco del server**: i titoli
  scaricati, le altre raccolte e le registrazioni. Di un film che c'è anche dal
  provider vede solo la copia sul disco; di una serie, solo gli episodi
  scaricati.
- Non vede TV, guida e catalogo del provider. **Lo decide il server**
  (`allowItem`): un titolo del provider risponde come se non esistesse, anche a
  chi ne conosce l'indirizzo.
- Non scarica, non registra, non elimina e non copia sul telefono, come un
  profilo Bambini: anche un download userebbe la connessione.
- Se un altro profilo non ha un PIN, Impostazioni lo segnala: altrimenti basta
  "Cambia profilo". In alternativa si blocca il dispositivo sul profilo.

Per i **profili Bambini** un titolo sul disco è per adulti se lo è una delle sue
versioni del provider, anche dopo che il provider non lo ha più. Prima la copia
scaricata, che non ha una categoria sua, era visibile a tutti.

Il database passa allo schema 23 (una colonna in più); l'interruttore è nei
backup.

## Non ancora

- Chiedere a un amministratore di scaricare un titolo.
- Scegliere quali titoli scaricati mostrare a ciascun profilo.
- Fermare subito ciò che il profilo sta già guardando quando si accende
  l'interruttore: vale dalla visione successiva.
