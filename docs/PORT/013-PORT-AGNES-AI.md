# 013-PORT-AGNES-AI.md: Provider agnes (Agnes AI), katalog campuran, dan dialek video kelima

Pass `app-serv`. Permintaan owner: **"penambahan provider agnes ai"**, dengan docs
`https://www.agnes-ai.com/en/docs/overview`, lalu **"Untuk BE (app-serv) commit dulu secara local supaya dapat
track histori"**.

|                      |                                                                                                                                                                                                                                                                                                                                                                       |
| -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Status**           | **CLOSED 2026-10-21** untuk registrasi, katalog, dan dialek video. Live dengan key asli: chat, tool, streaming, thinking, image, dan jalur poll terverifikasi lewat gateway; create video belum, karena antrean vendor penuh sepanjang jendela tes. Tiga commit lokal, `cf2d543`, `c06caa4`, `bbda3f6`, belum di-push. |
| **Mechanism**        | DURING (antislop)                                                                                                                                                                                                                                                                                                                                                     |
| **Permintaan owner** | Provider Agnes AI terdaftar dan bisa dipakai, bukan hanya masuk daftar. Key live diterima 2026-10-21 dan dipakai untuk menutup pembuktian chat, image, dan jalur video.                                                                                                                                                                                                  |
| **Kaitan**           | SPEC-API §7.4 dan §7.10 (diamendemen) + changelog 2026-10-21; `SYSTEM_MAP.md`; AGENTS.md §1.1, §1.2, §1.9, §2.4; PORT 011 (bentuk route video) dan PORT 012 (dialek video keempat)                                                                                                                                                                                      |
| **Tanggal**          | 2026-10-21                                                                                                                                                                                                                                                                                                                                                            |
| **Reference**        | `https://wiki.agnes-ai.com/en/docs/{overview,quickstart,agnes-25-flash,agnes-30-flash,agnes-image-25-flash,agnes-video-25,agnes-video-25-flash,pricing}.md`, diukur 2026-10-21; `GET https://apihub.agnes-ai.com/v1/models` (publik, tanpa auth). Reference 9Router `39e36d3d` tidak punya entri `agnes`.                                                              |

## 1. Ringkasan: yang terukur sebelum touch, dan yang berubah

| Yang diukur               | Sebelum pass                                                                 | Sesudah pass                                                                 |
| ------------------------- | ---------------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| Provider di registry      | 36                                                                           | 37 (`agnes`, priority 340)                                                    |
| Katalog Agnes             | Tidak ada entri                                                              | 2 chat, 3 image, 1 video (persis `GET /v1/models`)                            |
| Dialek video              | 4: xAI default, openrouter, tokenrouter, vertex                              | 5: ditambah `agnes` (create `/v1/videos`, poll `/agnesapi`)                   |
| Blok media image          | Tidak ada                                                                    | `/v1/images/generations` dengan `apikey`/`bearer` eksplisit                   |
| Pasangan pricing          | 505                                                                          | 511 (enam pasangan Agnes, semuanya unpriced)                                  |
| Tes registry/service      | 36 provider, 4 dialek                                                        | 37 provider, 5 dialek, tes dialek Agnes                                       |

Berkas: `tools/registry-gen.mjs`; `internal/registry/{registry.yaml,embedded_test.go,provider_agnes_test.go,testdata/pricing_corpus.json}`;
`internal/service/{media_video_agnes.go,media_video_agnes_test.go,media_video_plan.go,media_video_test.go,media_call_entries_test.go}`;
`internal/service/{media_video_read.go,media_video_progress.go}` (perbaikan progress TokenRouter, commit `cf2d543`);
`docs/SPEC-API/001-SPEC-API.md`; `SYSTEM_MAP.md`; `README.md`; `app-serv/README.md`.

## 2. Keputusan pass ini

**D1. Katalog mengikuti endpoint, bukan halaman docs.** `GET /v1/models` menyajikan enam id:
`agnes-2.5-flash`, `agnes-3.0-flash`, `agnes-image-2.0-flash`, `agnes-image-2.1-flash`,
`agnes-image-2.5-flash`, `agnes-video-2.5-flash`. Docs juga menyebut `agnes-2.5-pro`, `agnes-2.5-pro-beta`,
`agnes-3.0-pro`, dan `agnes-video-2.5`, tetapi endpoint publik tidak menyajikannya. Model yang tidak bisa
dilayani tidak didaftarkan; menambahkannya berarti menawarkan request yang selalu ditolak.

**D2. Entri provider adalah deklarasi app-serv.** Reference tidak punya `agnes`, jadi seluruh entri hidup di
`APP_SERV_PROVIDER_ENTRIES` pada generator. Dokumen yang di-commit sudah menyimpang dari hasil generasi penuh
di provider lain (base URL opencode, retry qoder, beberapa model, komentar tangan), sehingga regenerasi utuh
akan mengembalikan perubahan itu. Blok Agnes disisipkan langsung, lalu **dibuktikan identik** dengan blok yang
dihasilkan generator; regenerasi berikutnya mereproduksi entri yang sama. Rekonsiliasi drift itu pass terpisah
(R2).

**D3. Satu task id membawa video id dan model.** Poll Agnes adalah
`GET /agnesapi?video_id=…&model_name=…` di host yang sama, dan task `keyframe`/`reference` ditolak tanpa
`model_name`, sedangkan route poll gateway tidak membawa model. Create karena itu menjawab
`base64url(video_id + "|" + model)` sebagai `task_id`; poll men-decode keduanya. Video id mentah tetap
diterima dan poll menghilangkan `model_name`, bentuk yang vendor baca untuk mode `text`. Model diambil dari
field `model` pada jawaban create (R1).

**D4. Blok image menamai kredensialnya sendiri.** Reference tidak menulis `auth_type`/`auth_header` pada blok
image mana pun, dan media plane app-serv tidak mengirim kredensial saat blok tidak menamainya. Blok Agnes
karena itu menulis `apikey`/`bearer` eksplisit. Provider image lain belum diperbaiki di pass ini (R3).

**D5. Pricing tidak ditebak.** Tabel pricing reference tidak mengenal Agnes, jadi keenam pasangan masuk corpus
sebagai unpriced dan usage mencatat nol. Halaman pricing vendor memang mencantumkan keenam model di `$0` selama
promosi, sehingga nol adalah angka yang benar hari ini, bukan angka yang hilang.

## 3. Verifikasi

| Gerbang               | Hasil                                                                                                  |
| --------------------- | ------------------------------------------------------------------------------------------------------ |
| `go-lint.sh`          | PASS: staticcheck (dua tag) dan golangci-lint **0 isu**                                                |
| `go-headers.sh`       | PASS: 1456 berkas Go membawa header lengkap                                                            |
| `antislop.sh`         | PASS seluruh pemeriksaan, termasuk R-02 dan panjang blok doc                                            |
| `secrets.sh`          | PASS: tidak ada kebocoran di perubahan yang di-commit                                                  |
| `contract-drift.sh`   | PASS: 14 kode error sepakat di SPEC dan panel                                                          |
| `go-test.sh`          | PASS: `go test -race -count=1 ./...` seluruh `app-serv`, 20 paket `ok`; suite integrasi di-skip karena `PANNELAI_TEST_POSTGRES_DSN` tidak diekspor |
| `go test -race`       | PASS terarah untuk `./internal/registry` dan `./internal/service` (23,4s dan 82,2s)                    |
| HEAD terisolasi       | `git worktree` di `c06caa4`: `go build ./...` sukses, registry dan service hijau                       |
| Live, upstream langsung | chat `agnes-3.0-flash` 200 (`pong`), tool call 200 (`get_weather({"city":"Jakarta"})`), streaming 8 frame SSE + `[DONE]`, thinking 200 dengan `reasoning_content` lewat `chat_template_kwargs`, image `agnes-image-2.5-flash` 200 (URL, 10,2s) |
| Live, lewat gateway   | chat `agnes/agnes-3.0-flash` 200, `agnes-2.5-flash` 200, tool 200 (`tool_calls`), streaming 9 frame SSE + `[DONE]`, thinking 200 (`reasoning_content` diteruskan), image 200 (URL, 12,7s) |
| Video create          | **Belum bisa**: Agnes menjawab 503 `video_queue_full` pada 20 percobaan selama ~16 menit, langsung maupun lewat gateway (gateway meneruskan 502 dengan pesan vendor). Poll dengan task id palsu menjawab 502 "task not found", jadi URL `/agnesapi` dan bearer-nya benar |
| Model berbayar        | `agnes-2.5-pro-alpha` dan `agnes-video-2.5` menjawab 403 `insufficient_user_quota` (saldo akun $0); model gratis tetap jalan |

Yang belum diukur hanya satu putaran create sukses + poll sampai `url` terisi, karena antrean video vendor penuh
sepanjang jendela tes. Semua jalur lain (chat, tool, streaming, thinking, image, poll error, usage/log) sudah
melewati gateway dengan key asli.

Catatan operasional: provider ini dipin ke pool proxy `__none__` di `settings.network.provider_proxies`, karena
pool proxy global yang aktif membuat setiap panggilan berhenti di deadline 30s. Tanpa pin itu chat Agnes tidak
pernah sampai ke upstream.

## 4. Residu

- **R1 (blocked, antrean vendor).** Create video belum pernah sukses, jadi jawaban create yang sebenarnya belum
  terlihat. Yang harus dikonfirmasi saat antrean terbuka: jawaban itu menggemakan `model`, karena task id
  keyframe/reference bergantung padanya; tanpa echo itu poll jatuh ke mode `text`.
- **R2 (MEDIUM, pass terpisah).** Dokumen registry yang di-commit menyimpang dari generasi penuh di provider
  lain. Selama drift itu ada, regenerasi utuh bukan operasi yang aman. Ukurannya sudah diikat (2026-10-25,
  generator dibandingkan terhadap referensi yang di-pin `9router@39e36d3d`): 38 provider di kedua sisi, dan
  setiap blok `media` identik secara isi, jadi pass image/video/Higgsfield di atas tidak menambah drift. Sisa
  penyimpangan ada empat, semuanya transport chat: `opencode` (`x-opencode-client`), `opencode-zen`
  (`inference/v1`), serta `qoder` dan `qoder-cn` (tangga `retry` free-pool). Pass R2 tinggal memindahkan
  empat aturan itu ke generator, dan tidak menyentuh media.
- **R3 (closed 2026-10-25).** Blok image provider lain (`openai`, `xai`, `openrouter`, dan seterusnya) tidak
  menamai kredensial, sehingga media plane mengirim request tanpa bearer. Generator sekarang menulis
  `IMAGE_AUTH` ke setiap blok image (`tools/registry-gen.mjs`), dan `internal/registry/registry.yaml` sudah
  disamakan. Dua blok yang bentuknya bukan OpenAI (Gemini dan HuggingFace) menamai `format` mereka sendiri
  supaya `mediaFormatSupported` menolak dengan nama alih-alih mengirim body OpenAI ke API yang tidak
  memahaminya. `provider_image_auth_test.go` menjaga tidak ada blok baru yang lolos tanpa kredensial.
- **R4 (LOW).** `agnes-video-2.5` (non-flash), `agnes-2.5-pro-alpha`, dan `agnes-2.5-pro-beta` terlihat di
  `/v1/models` milik akun ini tetapi tidak didaftarkan: katalog publik tidak menyajikannya dan saldo akun $0
  membuat ketiganya 403. `agnes-3.0-pro` masih "coming soon" di docs.
- **R5 (LOW, terverifikasi).** Thinking vendor ditulis sebagai `chat_template_kwargs.enable_thinking`, bukan
  dialek reasoning yang diporting. Model tidak ditandai reasoning, jadi gateway tidak menyuntik field itu
  sendiri; klien mengirimnya lewat body dan `reasoning_content` diteruskan balik, sudah diuji lewat gateway.
- **R6 (closed 2026-10-25).** Agnes menjawab 403 `insufficient_user_quota` untuk model berbayar, dan
  classifier memark key sebagai `AUTH_INVALID` (`consecutive_auth=1`, `status=error`), padahal key-nya sah.
  Efeknya model gratis ikut `NO_PROVIDER_AVAILABLE` selama jendela park. Bukti: `agnes-2.5-pro-alpha` 403 pada
  13:35, key langsung `status=error`. Sekarang bidang media membaca klasifikasi dari status + header + body lewat
  `dataplane.ClassifyMediaRefusal`, dan signature `agnes.model-quota` memetakannya ke `BILLING_EXHAUSTED` dengan
  aksi `rotate`: kunci tidak dipark, model $0 tetap terlayani, dan klien melihat kondisi akun, bukan kredensial.
- **R7 (closed 2026-10-25).** `video_queue_full` adalah 5xx, jadi key dipark 30s dan percobaan berikutnya
  menjawab `NO_PROVIDER_AVAILABLE`; percobaan berselang-seling 502/503 selama antrean penuh. Ini aturan 5xx
  yang sudah ada, bukan bug baru, tetapi membuat pesan vendor hilang di separuh percobaan. Signature
  `agnes.video-queue-full` membacanya sebagai throttle dengan cooldown 15 detik, dan klien menerima
  `RATE_LIMITED` (429) dengan pesan vendor utuh, jadi satu kondisi tidak lagi punya dua bentuk jawaban.
  Uji di lapisan rute (2026-10-25) menemukan janji ini belum penuh: header `Retry-After` hanya datang dari vendor,
  padahal Agnes tidak menyebut angka saat antreannya penuh, sehingga gateway memark kunci 15 detik sementara klien
  tidak diberi angka apa pun. Sekarang cooldown signature itulah yang dikirim (dibatasi ceiling yang sama), dan
  angka dari vendor tetap yang dipakai bila vendor menyebutnya.
- **R8 (LOW, disengaja).** Rencana Phase 0 menyebut tiga nama yang tidak lahir apa adanya. `ImageOverrides(raw)`
  dan `RewriteImageModel` menyatu jadi satu fungsi, `schema.ImageRequestBody(raw, model, bodyFields)`, karena
  menyaring anggota asing dan menulis ulang `model` terjadi pada map yang sama: dua fungsi berarti unmarshal lalu
  marshal dua kali demi hasil yang identik. `internal/service/media_plan_shared.go` juga tidak ada, sebab builder
  netral yang dimaksud sudah ada sebagai `canonicalImageRequest` dan `canonicalVideoRequest` (fallback plan ketika
  provider tidak punya dialek) plus `dataplane.MediaPath` untuk menggabungkan URL, jadi file ketiga hanya
  memindahkan beberapa baris tanpa menghapus duplikasi. Dicatat di sini supaya yang mencari file itu tidak menyangka
  bagiannya terlewat.
