# Haptic rounding comparison

From a full clone of this fork, run these commands on a little-endian Linux host with Git, Bash, g++ with C++20 support, Python 3 and NumPy.

```sh
git submodule update --init lib/WDL
bash tools/haptics-bench/check.sh
```

The script compares the original audio path at upstream commit `3c43774` with the rounding change at `ea2a109`. To test another revision available in the clone, pass its commit hash as the first argument. Both versions use the original WDL resampler and the same simulated transport. The script reads committed sources, leaves the working tree untouched and removes temporary build products on exit.

The test checks all 65,536 input codes on each channel at four gain settings. It also compares packet headers, emission ticks and silence handling. At unity gain, the first positive nonzero input should move from 259 to 130. For an 80 Hz sine with a peak of 200, the active channel should produce 1,680 nonzero samples in the first 3,000, up from zero.

The harness runs the real quantizer and packet builder with simulated USB, clock, queues and radio. It supplies placeholder speaker data. It cannot measure actuator force, CPU timing on the board or end-to-end latency.
