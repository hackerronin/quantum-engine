/*
Package quantum_engine provides a universal, high-performance tmux-based parallel orchestration engine.

================================================================================
BANGLISH INSTRUCTION & ARCHITECTURE GUIDE (Shohoj Bhashay Guide)
================================================================================

1. QUANTUM ENGINE ASHOLE KI?
   Classic tools gulo shadharonoto single process ba goroutine er moddhe shob run kore.
   Onek shomoy kono tool/script/API hang korle pura program atkey jay, network socket block hoy,
   ba system goroutine limit er karone slow hoye jay.

   Quantum Engine er concept holo:
   - Jekono boro kaaj (Subdomain scraping, Port scan, Hash cracking, Directory fuzzing) ke
     chhoto chhoto Chunks ba Tasks e vaangbe.
   - Protiti Task ke alada alada detached TMUX session e independent process hishebe run korabe.
   - Concurrency flag (-c) diye control kora jabe ekshathe shorbochho koyta tmux session cholbe.
   - Protita worker file-e output likhbe, r Quantum Engine real-time e sei file theke notun
     result collect kore deduplicate korbe r live ANSI dashboard UI te progress dekhabe.
   - Jodi kono task crash ba hang kore, baki session gulo smoothly cholte thakbe.
   - User Ctrl+C chaple sob tmux session clean-up hoye jabe, kono orphan process thakbe na.

2. KIVABE NOTUN PROJECT E INTEGRATE KORBEN? (3 Simple Steps)

   Step 1: Engine Configure & Initialize kora
   -----------------------------------------
   cfg := quantum_engine.DefaultConfig()
   cfg.Concurrency = 10         // Classic -c flag (0 = unlimited)
   cfg.MergedOutputFile = "all_results.txt"
   cfg.Title = "MY NEW PROJECT SCAN"
   cfg.HitsLabel = "Subdomains Found"

   engine, err := quantum_engine.New(cfg)
   if err != nil {
       log.Fatal(err)
   }

   Step 2: Tasks create kore Engine e Add kora
   -------------------------------------------
   for _, src := range sources {
       engine.AddTask(quantum_engine.Task{
           ID:      src.Name,
           Command: fmt.Sprintf("my_tool --source %s --domain %s --out %s", src.Name, target, outFile),
       })
   }

   Step 3: Run kora
   ----------------
   summary, err := engine.Run(context.Background())
   fmt.Printf("Done in %v! Total hits: %d\n", summary.Duration, summary.TotalHits)

================================================================================
REAL-WORLD SCENARIOS (Beboharer Udahoron)
================================================================================

Scenario A: 70ta Subdomain Source Ekshathe Run Kora
----------------------------------------------------
Target: example.com
Apnar kache 70 ta active source ache (crtsh, alienvault, shodan, etc.)
- 70 ta Task banaben:
    for _, s := range seventySources {
        engine.AddTask(quantum_engine.Task{
            ID:      s,
            Command: fmt.Sprintf("subx_worker -source %s -domain %s -worker-out %s", s, domain, outFile),
        })
    }
- engine.Run() dile ekshathe 70 ta tmux session open hobe r super-fast speed e subdomains ber hoye ashbe.

Scenario B: Hash Cracking (1000 words wordlist -> 100 words per session)
-------------------------------------------------------------------------
Target: MD5 hash crack
Wordlist: 1000 ta passwords ache
- SplitWordlistIntoChunkFiles("passwords.txt", 100, "/tmp/chunks")
- Ete 10 ta chunk file toiri hobe (chunk_0001.txt, chunk_0002.txt, etc.)
- Protiti chunk er jonno ekta kore Task banaben:
    for i, chunkFile := range chunkFiles {
        engine.AddTask(quantum_engine.Task{
            ID:      fmt.Sprintf("hash_chunk_%d", i+1),
            Command: fmt.Sprintf("hashcat -m 0 target_hash.txt %s --outfile=%s", chunkFile, outFile),
        })
    }
- Concurrency (-c 5) dile ekshathe 5 ta tmux session parallel e hash crack korbe.

Scenario C: Active Port Scanning (1-100 or 1-65535 ports chunked)
-----------------------------------------------------------------
Target: 192.168.1.50
Port Range: 1 to 1000 (chunk size: 100)
- chunks := quantum_engine.GeneratePortChunks(1, 1000, 100)
- Ete 10 ta port range chunk paben (1-100, 101-200, etc.)
- Protita chunk er jonno alada tmux worker spawn hobe:
    for _, chunk := range chunks {
        engine.AddTask(quantum_engine.Task{
            ID:      fmt.Sprintf("port_%d_%d", chunk.StartPort, chunk.EndPort),
            Command: fmt.Sprintf("nc -zv -w 1 %s %d-%d", targetIP, chunk.StartPort, chunk.EndPort),
        })
    }
*/
package quantum_engine
