# 014-PORT-TOKENHARBOR.md: Provider tokenharbor sebagai entri registry bawaan

Pass `app-serv`. Permintaan owner: menambahkan provider baru tokenharbor.ai mengikuti pola provider yang
sudah ada, dan tidak lagi lewat node custom.

|                        |                                                                                                                                                                                                 |
| ---------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Status**             | **CLOSED 2026-11-27.** Entri registry mendarat dan migrasi PostgreSQL selesai: node 0, 6 endpoint plus 6 key di `tokenharbor`, 2 combo direpoint. Verifikasi: registry suite hijau, `go build`, `go-headers`, `go-lint`, `antislop` PASS. Live lewat gateway 2026-11-27 pada `tokenharbor/deepseek-v4.1-flash:free`: chat, tool, streaming, dan reasoning menjawab 200.                                                                                                                                       |
| **Mechanism**          | DURING (antislop)                                                                                                                                                                                |
| **Scope**              | `app-serv/` (generator registry, `registry.yaml`, tes registry, korpus pricing), `SYSTEM_MAP.md`, `docs/SPEC-API`, dan migrasi data PostgreSQL |
| **Permintaan owner**   | "Menambahkan provider baru (tokenharbor.ai), untuk case provider bisa mengikuti pola yang sudah ada. Jadi, kita buat provider dedicated lainnya mengikuti yang sudah ada untuk tokenharbor." |
| **Kaitan**             | SPEC-API-001 §7.4; PORT 013 (pola agnes); AGENTS.md §1.1, §1.2, §1.9                                                                                                                             |
| **Tanggal**            | 2026-11-27                                                                                                                                                                                       |
| **Reference**          | `open-sse/providers/registry/tokenharbor.js` di checkout 9router, ditambahkan sesudah pin `39e36d3d`                                                                                           |

## 1. Yang diukur sebelum perubahan

| Yang diukur                | Sebelum                                                                                              |
| -------------------------- | ---------------------------------------------------------------------------------------------------- |
| Entri registry `tokenharbor` | Tidak ada. `tokenharbor` tidak ada di `KEEP_PROVIDERS`, jadi generator membuang entri reference-nya |
| Node custom `TH HARBOR 1`  | 1 baris `provider_nodes`, id `openai-compatible-0386BKG9Q4DYZPYC01VJH4C51G`, prefix `th-1`, base `https://tokenharbor.ai/v1` |
| Endpoint/key node          | 6 endpoint (`Key 1` sampai `Key 6`), 6 key, semuanya `active`                                        |
| Combo yang menunjuk node   | 2: `pi-agent` dan `rs-agent`, ref `openai-compatible-.../deepseek-v4.1-flash:free`                   |
| Alias yang menunjuk node   | 0                                                                                                    |
| Riwayat                    | 2284 `usage_records`, 359 `request_logs` (tetap disimpan)                                            |
| Signature 429 tokenharbor  | Sudah di-seed: `tokenharbor.heavy-load` dan `tokenharbor.free-allowance`                             |

## 2. Keputusan

**D1. Entri adalah deklarasi app-serv, bukan hasil regenerate.** Reference yang di-pin (`39e36d3d`) belum
punya `tokenharbor`; checkout sekarang (`87a74e1b`) menghasilkan 322 baris drift di provider lain. Blok
ditulis di `APP_SERV_PROVIDER_ENTRIES` (`tools/registry-gen.mjs`) lalu disisipkan ke `registry.yaml`, sama
seperti agnes. Saat pin reference di-bump dan `tokenharbor` masuk `KEEP_PROVIDERS`, entri app-serv otomatis
kalah oleh entri reference.

**D2. Tanpa connector Go.** Wire-nya OpenAI polos (`/v1/chat/completions`, `/v1/models`). Fallback
`provider.Default` melayaninya, `retry {429: 2}` dibaca dari registry lewat `Transport.Retry.Attempts`, dan
kedua kalimat 429-nya sudah diklasifikasi classifier. Nilai retry dibawa apa adanya dari reference; `retryBudget`
tetap membatasi POST non-idempotent ke satu retry, jadi angka 2 tidak menambah percobaan di jalur chat.

**D3. Chat-only.** Tidak ada blok media dan tidak ada `service_kinds`; model tanpa `kind` adalah model chat.

**D4. Seed 6 model plus passthrough.** Seed adalah katalog offline. `passthrough_models: true` membuat id
lain tetap dirutekan, dan katalog live datang dari `/v1/models`.

**D5. Pricing diregenerasi pada pin yang sama.** Reference pricing tidak punya entri provider tokenharbor,
tetapi tabel `MODEL_PRICING`-nya mengenal id bare seperti `claude-opus-5.5` dan
`deepseek-v4.1-flash:free`, jadi lima dari enam pasangan tetap berharga dan hanya `gpt-6-sol` yang unpriced.
Korpus diregenerasi dengan `tools/pricing-gen.mjs` pada worktree reference `39e36d3d`, bukan dengan checkout
sekarang, supaya `pricing.json` tidak berubah dan hanya enam pasangan tokenharbor yang bertambah.

**D6. Migrasi data, bukan hapus mentah.** Dua combo menunjuk node, jadi delete lewat route aplikasi ditolak;
enam key masih aktif, jadi delete mentah membuang kredensial yang jalan. Rencana: pindahkan enam endpoint
(key ikut lewat `endpoint_id`) ke `provider_id = 'tokenharbor'`, repoint dua combo ke
`tokenharbor/deepseek-v4.1-flash:free`, hapus `provider_nodes` dan `models_custom` node, lalu biarkan
`usage_records` dan `request_logs` sebagai riwayat. Pin proxy per-provider ikut pindah:
`settings.network.provider_proxies` menyimpan entri id node lama dengan `pool_id: __none__`, dan kuncinya adalah
provider id. Entri itu diganti menjadi `tokenharbor: {pool_id: __none__}`; tanpa itu provider jatuh ke pool proxy
global yang sudah stale dan setiap panggilan berhenti di deadline 30 detik (terukur 2026-11-27).

## 3. Berkas yang berubah

- `app-serv/tools/registry-gen.mjs`: blok `APP_SERV_PROVIDER_ENTRIES.tokenharbor`.
- `app-serv/internal/registry/registry.yaml`: blok tokenharbor, identik dengan output generator.
- `app-serv/internal/registry/provider_tokenharbor_test.go`: tes entri baru.
- `app-serv/internal/registry/embedded_test.go`: count 38 menjadi 39.
- `app-serv/internal/registry/testdata/pricing_corpus.json`: enam pasangan unpriced.
- `SYSTEM_MAP.md`: jumlah provider dan catatan tokenharbor.
- `docs/SPEC-API/001-SPEC-API.md`: changelog §7.4, tanpa route baru.
- Data PostgreSQL: `provider_nodes`, `upstream_endpoints`, `combos`, `models_custom`.

## 4. Verifikasi

| Gerbang | Perintah                                                                 |
| ------- | ------------------------------------------------------------------------ |
| Build   | `go build ./...`                                                         |
| Registry | `go test -race -count=1 ./internal/registry`                            |
| Header  | `scrypts/gates/go-headers.sh`                                            |
| Lint    | `scrypts/gates/go-lint.sh`                                               |
| Antislop | `scrypts/gates/antislop.sh`                                             |
| Pricing | `node tools/pricing-gen.mjs <worktree 39e36d3d>`; `pricing.json` tidak berubah, korpus bertambah 6 entri tokenharbor, 5 priced dan 1 unpriced |
| Data    | `select` sebelum dan sesudah: node 0, enam endpoint di `tokenharbor`, dua combo menunjuk `tokenharbor` |

## 5. Residu

- Verifikasi live 2026-11-27: chat, tool, streaming, dan reasoning menjawab 200 lewat gateway `:9191` dengan
  key gateway milik operator. Host upstream terjangkau: `https://tokenharbor.ai/v1/models` menjawab 401 tanpa key.
- Bump pin reference ke revisi yang memuat `tokenharbor.js` adalah pass terpisah. Sesudah itu entri
  app-serv bisa dihapus dan diganti entri reference.
- Baris riwayat `usage_records` dan `request_logs` tetap membawa id node lama. Itu disengaja, karena
  keduanya menyimpan `provider_id` sebagai teks tanpa FK dan menghapusnya berarti menghapus bukti pemakaian.
