# Lokalny przegląd publicznej kopii launchera

Data: 2026-11-30. Punkt wyjścia: CobbleThrone Launcher 0.2.4.
Status: źródła opublikowane w repozytorium
https://github.com/GMatek/cobblethrone-launcher . Brak podpisu Authenticode
i zmian w produkcyjnym kanale.

## Zawartość i pochodzenie

- Skopiowano wyłącznie jawnie wybrane źródła Go launchera/testów, `go.mod`,
  `VERSION`, `branding.json` oraz używane PNG/ICO.
- 13 oryginalnych plików pozostało identycznych bajtowo; 5 plików dostosowano
  do publicznego builda. Pierwotne SHA-256 zapisano w `SOURCE_ORIGIN.json`.
- Zachowano oryginalny publiczny klucz Ed25519. SHA-256 pliku:
  `ea75ae232195576cfeff6f031d7f5c5030934d1a7855d55e81878f0ee1616d23`.
- Nie przeniesiono historii prywatnego projektu ani konfiguracji wdrożenia.
  Opublikowano osobny pierwszy commit `bd7141f` na gałęzi `main` repozytorium
  GitHub `GMatek/cobblethrone-launcher`.
- Nie skopiowano serwera/pluginów/światów, kont, tokenów, `.env`, kluczy
  prywatnych, binariów moda RPG, Fabric API, Prism ani Minecrafta.

## Udokumentowane dostosowania

1. `install.go`: usunięto osadzanie gotowej paczki modów. Publiczny EXE
   pobiera ją przez dotychczasowy podpisany kanał. Metadane startowe pozostały.
2. `channel.go`: sprawdzany jest pusty payload oraz integralność wyglądu;
   niekompletny lokalny kanał zgłasza błąd zamiast używać nieistniejącej paczki.
   Weryfikacja podpisów Ed25519, HTTPS, SHA-256 i numerów kanału jest zachowana.
3. `install_test.go`, `v2_test.go`: zamiast prywatnego JAR-a używane są
   syntetyczne dane testowe; dodano kontrolę braku osadzonych modów i licencji.
4. `main_windows.go`, nowy `licenses.go`: dodano eksport informacji
   licencyjnych osadzonych w EXE przez `--licenses PLIK`.
5. Zastąpiono zależny od prywatnego repozytorium `package.py` lokalnym
   `build.py`. Nie ma generowania prywatnego klucza ani publikacji manifestu.
6. Dołączono źródła rsrc v0.10.2 z MIT i AUTHORS; nie trzeba pobierać tego
   narzędzia podczas kompilacji. Dołączono licencje, dokumentację i audyt.

## Licencje

Przegląd importów i źródeł nie wykazał zależności wymagającej zmiany licencji
własnego kodu launchera z MIT. Go ma licencję BSD-3-Clause, rsrc — MIT;
zachowano ich informacje o prawach, warunki i dodatkowe zapisy patentowe Go.
Prism GPL-3.0-only pozostaje osobnym programem pobieranym od producenta,
bez kopiowania jego kodu lub binariów do tej kopii.

MIT własnego kodu zakłada prawa właściciela projektu do tego kodu.
Autor własnego kodu w LICENSE/README: Matheus Gierak, zgodnie ze wskazaniem
właściciela projektu. Publiczny kontakt: https://github.com/GMatek . Adres
repozytorium podano w README. Logo/ikony nie zostały automatycznie objęte MIT;
opisano je w `branding/LICENSE.md`. Ich prawa do publicznej dystrybucji
wymagają przeglądu właściciela. Nie znaleziono tekstowych/EXIF metadanych w PNG
ani PNG zawartych w ICO. To nie jest weryfikacja autorstwa grafik.

Szczegóły i oficjalne źródła licencji: `THIRD_PARTY_NOTICES.md`.

## Budowanie i testy

- Go 1.26.8, Python 3.14; kompilacja na Linux dla Windows x64 GUI.
- `GOPROXY=off`, oddzielne puste początkowo cache, lokalne źródła rsrc.
  Build nie wymaga prywatnego projektu ani dostępu do serwera aktualizacji.
- Domyślny `build.py`, ponowiony po wpisaniu autora do licencji: 11 głównych
  testów PASS, 1 opcjonalny test Prism SKIP.
- Osobny przebieg z zewnętrznym oficjalnym archiwum Prism: **12 PASS, 0 FAIL,
  0 SKIP**. Archiwum testowe nie zostało skopiowane do publicznego katalogu.
- Build czystej dodatkowej kopii z `--without-branding`: PASS; brak zasobu
  ICO i brak osadzonych modów. Główny artefakt z logo zachowano.
- Zweryfikowano nagłówki MZ/PE, architekturę AMD64, podsystem Windows GUI,
  SHA-256 oraz brak tabeli podpisu Authenticode.
- `dist/Cobblethrone.exe`: około 8,63 MiB.
  SHA-256: `7ceef0da321f04dfc5bdca97462c02dc0fb58334a5a6b735693a6c5985d8146f`.
- Logi: `build/tests.jsonl`, `build/optional-prism-tests.jsonl` oraz
  `build/no-branding-build-info.json`; metadane: `dist/BUILD_INFO.json`.

Nie uruchamiano okna/gry na Windows ani testu `go test -race`.

## Audyt sekretów

Automatyczny skan źródeł, metadanych, grafik, EXE i zawartości ZIP-ów:
**brak wykrytych sekretów lub zabronionych plików**. Sprawdzono m.in. markery
kluczy prywatnych, popularne formaty tokenów, JWT, hashe haseł, dane dostępowe
w URL, prywatne adresy/ścieżki, konta oraz pliki środowiska. Kontrole negatywne
potwierdziły wykrywanie przykładowego klucza, tokenu, `.env` i wpisów archiwum.

Testy zawierają sztuczne wartości takie jak `secret`, `Player_1` i fikcyjne
profile. Nie pochodzą one z kont produkcyjnych. Adresy e-mail w AUTHORS rsrc
to publiczne informacje o autorach wymagane do zachowania przypisania.

`audit_public.py` nie wyświetla znalezionych wartości. Bieżące szczegóły
skanu: `AUDIT_REPORT.json`. Reguły nie gwarantują wykrycia każdego możliwego
sekretu; przed pushem potrzebny jest również przegląd człowieka.

## Dalsze prace przed wydaniem produkcyjnym

- Ustalić prawa i warunki dalszej dystrybucji grafik.
- Zdecydować o nowym wydaniu publicznego wariantu oraz zmianie podpisanego
  kanału. Zachowany produkcyjny kanał może zastąpić lokalny EXE obecną binarką
  produkcyjną, która nadal ma osadzoną paczkę. Nie zmieniano tego kanału.
- Osobno przejść weryfikację usługi podpisującej; MIT i ten eksport nie
  nadają podpisu Authenticode ani nie oznaczają akceptacji przez SignPath.
- Powtórzyć build po zmianie autora/licencji i końcowy skan przed publikacją.

Te punkty dotyczą wydawania programu, a nie możliwości lokalnego zbudowania źródeł.
