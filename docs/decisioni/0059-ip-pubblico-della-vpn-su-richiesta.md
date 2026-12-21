# 0059 — IP pubblico della VPN: chiesto a Cloudflare solo quando premi

Stato: **Proposta** (21 dicembre 2026; da approvare)

## Il problema

In Impostazioni → VPN, per ogni VPN in uso, VodMax mostra l'indirizzo
pubblico con cui il provider ti vede e il suo paese. Per saperlo deve
chiederlo a un servizio esterno: `https://1.1.1.1/cdn-cgi/trace`, di
Cloudflare. Fino alla 0.6.25 la richiesta partiva da sola a ogni apertura
della pagina e dopo ogni salvataggio, e nessun testo lo diceva.

Va contro il terzo principio della [direzione](../direzione.md): quello che
esce di casa lo sceglie l'utente, e la pagina dice cosa esce. Con una VPN
esterna (sul router o sul dispositivo) la richiesta parte dalla rete del
server: se quella VPN è giù, Cloudflare vede l'indirizzo di casa.

## La decisione

- Al posto dell'indirizzo c'è il pulsante **Mostra l'IP visto dal
  provider**. La richiesta parte solo quando lo premi, una per pressione.
- Sotto il pulsante una nota nomina Cloudflare (1.1.1.1) e dice da dove
  passa la richiesta: attraverso quella VPN, oppure dalla rete del server
  se la VPN è esterna.
- Il pulsante c'è solo per una VPN collegata o in uso.
- La richiesta non porta dati di VodMax, del provider o dell'abbonamento.
  Cloudflare vede solo l'indirizzo da cui arriva. VodMax non salva la
  risposta: ricaricando la pagina si chiede di nuovo.
- Il server non cambia: `GET /api/v1/vpn/{id}/ip`, solo per gli
  amministratori.

## Alternative scartate

- **Mostrarlo da solo, con la nota**: la pagina direbbe cosa esce, ma non
  lo sceglierebbe l'utente.
- **Un interruttore nelle impostazioni**: una scelta in più da ricordare
  per una verifica che si fa di rado.

## Non ancora

- Scegliere un servizio diverso da Cloudflare.
- Avvisare se l'indirizzo della VPN esterna è quello di casa.
