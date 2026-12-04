# Engineering validation protocol

1. Record commit, OS, CPU, memory, runtime version, configuration and exact commands.
2. Run automated tests before each experiment. Keep raw results in a separate results directory.
3. Warm up, run at least five repetitions, record median and tail measurements and report sample count. Compare only identical workloads and hardware. Never report hypothetical results as measured.
4. Exercise normal operation, invalid input, saturation, loss of a dependency and recovery. Record observed behavior and counterexamples, not only successful cases.
5. Capture screenshots of real dashboard state. Describe trust boundaries and known limitations in the README before publishing.

Use a load generator such as hey or wrk against `/proxy/demo`. Record 2xx, 429, 502, 503 counts separately; default per-IP cap is 20/s, burst 40. Compare direct origin versus proxy under equal load. Stop one origin and measure probe-to-ejection/recovery times. Do not confuse rejected requests with successful throughput.
