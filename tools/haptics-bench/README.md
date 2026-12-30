# Haptic rounding comparison

From a full clone of this fork, run these commands on a little-endian Linux host with Git, Bash, g++ with C++20 support, Python 3 and NumPy.

```sh
git submodule update --init lib/WDL
bash tools/haptics-bench/check.sh
```

The script compares the original audio path at upstream commit `3c43774` with the rounding change at `ea2a109`. To test another revision available in the clone, pass its commit hash as the first argument. Both versions use the original WDL resampler and the same simulated transport. The script reads committed sources, leaves the working tree untouched and removes temporary build products on exit.

The test checks all 65,536 input codes on each channel at four gain settings. It also compares packet headers, emission ticks and silence handling. At unity gain, the first positive nonzero input should move from 259 to 130. For an 80 Hz sine with a peak of 200, the active channel should produce 1,680 nonzero samples in the first 3,000, up from zero.

The harness runs the real quantizer and packet builder with simulated USB, clock, queues and radio. It supplies placeholder speaker data. It cannot measure actuator force, CPU timing on the board or end-to-end latency.

## H2 speaker transitions

To run the rounding regression against the working tree and test speaker transitions with the real Opus encoder and decoder, also install CMake and a native C compiler.

```sh
git submodule update --init lib/WDL lib/opus
bash tools/haptics-bench/check.sh --worktree
bash tools/haptics-bench/transitions.sh
```

The second test builds the checkout's Opus library for the host in a temporary directory. For repeated runs, set `OPUS_HOST_LIB` to an existing native `libopus.a` from the same checkout.

Each stereo haptic block carries a known pair of opposite values. The test checks every sample and decodes the speaker payload. For each packet mode it starts audio after 64 through 127 ms of vibration, delaying the encoded result by 0, 1 or 3 simulated milliseconds. The expected transmit tick is the first USB tick containing the last sample of the packet plus the injected delay if speaker audio is required.

Additional cases cover 1 ms clicks, fragmented USB input, counter wrap, the silence threshold, repeated gate transitions, a stalled encoder and stale results after a stream reset. Time stops at the call to `bt_write`. USB, FIFO scheduling and Bluetooth delivery are simulated. Testing on the board is still required to measure codec execution time, radio delays and physical response.
