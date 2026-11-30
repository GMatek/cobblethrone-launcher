# CobbleThrone Launcher

Native Windows x64 launcher for [CobbleThrone](https://cobblethrone.com),
prepared from launcher **0.2.4** for a separate public source repository.

Autor: **Matheus Gierak**
Kontakt publiczny autora: **[AUTHOR_PUBLIC_CONTACT]**
Adres repozytorium: **[PUBLIC_REPOSITORY_URL]**
Strona projektu: https://cobblethrone.com

Uzupełnij pozostałe pola kontaktu i adresu repozytorium przed publikacją.
Ten katalog jest lokalną kopią do przeglądu, z osobnym pierwszym commitem
i bez historii prywatnego projektu.

## Co robi launcher

- Sprawdza podpisany kanał HTTPS i sumy SHA-256 programu, modów oraz wyglądu.
- Przygotowuje osobną instancję Minecraft i oficjalny Prism Portable.
- Udostępnia wybór kont zapisanych w Prism; logowanie Microsoft obsługuje Prism.
- Weryfikuje zestaw modów i pozwala odłożyć dodatkowe mody do kopii.
- Zachowuje mechanizm aktualizacji EXE z przywróceniem poprzedniej wersji.

Gracz uruchamia jeden `Cobblethrone.exe`; plik konfiguracji nie jest wymagany.
Dane gry, Prism i konta powstają na komputerze gracza w
`%LOCALAPPDATA%\AnyTryRPG`. Launcher wymaga połączenia z kanałem aktualizacji.
Wersja paczki odniesienia to Minecraft 26.1.2 / RPG Client 0.28.3.

## Zakres tej kopii

Zachowano źródła launchera i testy, oryginalny **publiczny** klucz Ed25519,
publiczne metadane paczki oraz dwie używane grafiki. Nie skopiowano serwera,
pluginów, świata, danych graczy, historii Git, haseł, tokenów, `.env`, kluczy
prywatnych, binariów Prism ani binariów modów.

Produkcyjny EXE 0.2.4 zawierał startową paczkę modów. Publiczna kopia pobiera ją
z podpisanego kanału, zamiast osadzać nieopublikowany kod klienta RPG.
To udokumentowana adaptacja wydania 0.2.4, a nie kopia identyczna bajtowo z
produkcyjnym EXE. Opis różnic i sumy źródeł: `SOURCE_ORIGIN.json`, `REVIEW_REPORT.md`.
Ręczny tryb lokalny wymaga kompletnego podpisanego katalogu `kanal`.

## Wymagania do kompilacji

- **Go 1.23 lub nowsze**; sprawdzona wersja: **Go 1.26.8**, polecenie `go` w PATH.
- **Python 3.10 lub nowszy**, polecenie `python` albo `python3`.
- Windows, Linux albo macOS do kompilacji; wynik działa na Windows x64.

Nie potrzeba JDK, Gradle, kompilatora C, prywatnego klucza ani katalogu serwera.
`rsrc` v0.10.2 jest dołączone ze źródłami w `third_party/rsrc`. Po instalacji Go
i Pythona podstawowa kompilacja/testy nie pobierają nic z Internetu.

## Budowanie EXE — Windows PowerShell

Otwórz terminal w katalogu zawierającym ten README:

```powershell
go version
python --version
python build.py
python audit_public.py
```

Jeżeli Python jest dostępny przez program `py`, użyj `py -3 build.py` oraz
`py -3 audit_public.py`.

## Budowanie EXE — Linux / macOS

```bash
cd cobblethrone-launcher-public
go version
python3 --version
python3 build.py
python3 audit_public.py
```

Opcjonalnie wskaż kompilator zmienną `GO`, np. w PowerShell:

```powershell
$env:GO = 'C:\Tools\go\bin\go.exe'
python build.py
```

Skrypt generuje `build/` z publicznych metadanych i grafik, uruchamia testy Go,
kompiluje dołączone narzędzie ikon i buduje Windows EXE z `CGO_ENABLED=0`,
`GOOS=windows`, `GOARCH=amd64`, `-trimpath` i `-buildvcs=false`.

Wyniki:

- `dist/Cobblethrone.exe` — samodzielny EXE, bez podpisu Authenticode.
- `dist/Cobblethrone-launcher-0.2.4-windows-x64.zip` — EXE, instrukcja i licencje.
- `dist/LICENSES.txt` — komplet zachowanych informacji licencyjnych.
- `dist/BUILD_INFO.json` i `dist/SHA256SUMS` — wersje narzędzi, testy i sumy plików.
- `build/tests.jsonl` — wynik testów z ostatniego budowania.

Każda kompilacja nadpisuje lokalne `build/`, `dist/` oraz wygenerowany plik ikon.
Nie publikuje plików, nie podpisuje kanału i nie restartuje żadnej usługi.
Wariant bez osadzania zastrzeżonych grafik:

```bash
python3 build.py --without-branding
```

W Windows użyj odpowiednio `python`. Ten wariant pokazuje tekstowy nagłówek
i domyślną ikonę, ale nadal łączy się z oficjalnym kanałem, który może dostarczyć
grafiki. Samo pominięcie grafik nie gwarantuje akceptacji przez usługę podpisującą.

## Testy i ograniczenia

Sama kompilacja uruchamia testy instalacji, podpisów, HTTPS, konfiguracji,
weryfikacji modów, migracji ustawień, IPC, aktualizacji i publicznego bootstrapu.
Opcjonalny test rozpakowania prawdziwego Prism jest pomijany bez zewnętrznego
archiwum testowego. Można uruchomić go osobno na pobranym od producenta pliku:

```bash
python3 build.py --prepare-only
ANYTRY_TEST_PRISM_ZIP=/path/to/PrismLauncher-Windows-MinGW-w64-Portable-11.1.1.zip go test -count=1 ./...
```

W PowerShell ustaw `$env:ANYTRY_TEST_PRISM_ZIP` na lokalną ścieżkę, następnie
wykonaj `go test -count=1 ./...`. `go test -race` wymaga kompilatora C;
podstawowa kompilacja nie wykonuje testu race ani testów okna Windows.

**Publiczny build zachowuje produkcyjny kanał aktualizacji.** Po uruchomieniu
na Windows mechanizm samoczynnej aktualizacji może zastąpić lokalny EXE
oficjalnym EXE o innej sumie, nawet przy tym samym numerze wersji. Przed
publikacją tego wariantu trzeba zaplanować nowe wydanie i zatwierdzić jego
podpisany manifest. W tej kopii niczego takiego nie wykonano.

EXE nie posiada Authenticode. MIT ani podpis kanału Ed25519 nie zastępują
podpisu wydawcy Windows; blokada Smart App Control może nadal wystąpić.

## Klucz publiczny i konfiguracja

`bootstrap/public-key.txt` to klucz **publiczny** z obecnego launchera.
Jest niezbędny do sprawdzania podpisów aktualizacji i powinien trafić do Git.
Nie umożliwia tworzenia podpisanych aktualizacji. Jego SHA-256 zapisano w
`SOURCE_ORIGIN.json`; nie dodawaj do repozytorium odpowiadającego mu klucza prywatnego.

Domyślny adres: https://updates.cobblethrone.com/latest.json . Opcjonalny lokalny
`launcher-config.json` może nadpisać adres polem `updateUrl`; podpis nadal musi
pasować do zachowanego klucza. Konfiguracje lokalne są ignorowane przez Git.
Fork korzystający z własnego kanału musi jawnie wybrać własny klucz zaufania
i przechowywać jego część prywatną poza źródłami.

## Licencje

Własny kod launchera i skryptów: **MIT**, plik `LICENSE`.
Zależności: `THIRD_PARTY_NOTICES.md`, `LICENSES/`, `third_party/rsrc/LICENSE.txt`.
Logo, ikony i marka: **osobny zakres praw**, `branding/LICENSE.md`; nie MIT.
Przed publikacją uzupełnij dane kontaktowe i potwierdź prawa do grafik.

Informacje licencyjne są także wewnątrz samego EXE. Można je zapisać do pliku:

```powershell
.\dist\Cobblethrone.exe --licenses .\LICENSES-export.txt
```

Prism Launcher jest zewnętrznym programem GPL-3.0-only, uruchamianym przez CLI.
Projekt nie jest Prism Launcher ani oficjalnym produktem Mojang/Microsoft.
Licencja MIT nie obejmuje Minecrafta, Prism ani pobieranych modów.

## Kontrola przed publikacją

```bash
python3 audit_public.py --self-test
python3 audit_public.py
```

Skan kontroluje także pliki wewnątrz ZIP-ów. Raport nie drukuje znalezionych
wartości sekretów. Używa reguł dla kluczy, tokenów i prywatnych danych oraz
kontroli nazw/ścieżek; nie daje matematycznej gwarancji wykrycia każdego sekretu.
Kontrolę człowieka należy powtórzyć przed pierwszym pushem.

`build/`, `dist/`, EXE, lokalne konta, konfiguracje, pliki środowiska i klucze
prywatne są objęte `.gitignore`. Przygotowano lokalny pierwszy commit i zdalne
repozytorium GitHub; publikacja oczekuje na skonfigurowanie uwierzytelnienia.
