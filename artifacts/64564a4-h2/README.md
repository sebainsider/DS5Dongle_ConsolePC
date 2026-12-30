# Pico 2 W · H2 and Haptics Lab 1.7

This branch stores the exact test files for the speaker transition comparison. The stable release remains unchanged. Both UF2 files are for Raspberry Pi Pico 2 W at the stock 150 MHz clock. Select just one UF2 at a time.

| File | Description |
| --- | --- |
| [ds5-bridge-pico-2-w-64564a4.uf2](ds5-bridge-pico-2-w-64564a4.uf2) | Reference from commit 64564a4 |
| [ds5-bridge-pico-2-w-64564a4-h2.uf2](ds5-bridge-pico-2-w-64564a4-h2.uf2) | Experimental H2 from commit e42d42f, built with VERSION=64564a4-h2 |
| [DS5-Haptics-Lab-1.7-Windows-x64.zip](DS5-Haptics-Lab-1.7-Windows-x64.zip) | Continuity test for Windows 10/11 x64 from commit 56e576e. Unsigned, with source and instructions |
| [DS5-H2-pruebas.zip](DS5-H2-pruebas.zip) | H2 patch, simulated tests and results against the reference |
| [SHA256SUMS.txt](SHA256SUMS.txt) | SHA-256 checksums for all four files |

Download a file from its GitHub page using **Download raw file**. Compare its SHA-256 with the checksum list before testing. On Windows use `Get-FileHash -Algorithm SHA256 .\filename` in PowerShell.

See the [lab instructions](../../tools/hapticslab/README.md) and [host tests](../../tools/haptics-bench/README.md). In Continuidad, listen for all eight beeps from the controller itself. A saved accelerometer measurement alone cannot establish whether the speaker worked. Speaker output after Bluetooth reconnect still needs verification.

For development use the master branch. The source there includes H2 and the lab. The patch in the test ZIP is for the reference commit only.
