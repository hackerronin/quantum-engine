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
   - Jekono boro kaaj (Subdomain scraping, Reverse IP, Port scan, Hash cracking, Directory fuzzing) ke
     chhoto chhoto Chunks ba Tasks e vaangbe.
   - Protiti Task ke alada alada detached TMUX session e independent process hishebe run korabe.
   - Concurrency flag (-c) diye control kora jabe ekshathe shorbochho koyta tmux session cholbe.
   - Protita worker file-e output likhbe, r Quantum Engine real-time e sei file theke notun
     result collect kore deduplicate korbe r live ANSI dashboard UI te progress dekhabe.
   - Sentinel files (.done) bebohar korar karone CPU load 0% er kachakachi thake.
   - Streaming architecture er karone 50 Million line er file dilew RAM < 20MB thakbe!

2. BIG-LIST INPUT WORKFLOW (Zero-RAM & Low-CPU Architecture):
   Jokhon 5 lakh ba 3 crore (30M) line er boro list input dewa hoy:
   - FastCountLines: Linux er native SIMD `wc -l` bebohar kore 0.02 second e 30M line count kore.
   - StreamFileLines / StreamFileBatches: File ke ekdom e RAM e load kore na! Line by line stream kore.
   - Bounded Channels: Memory te shudhu matro active concurrency er shoman task thake.
   - Sharded Deduplication: 32-way sharded FNV-1a 64-bit hash map use kore, jar fole 100 ta
     worker ekshathe write korlew kono lock contention hoy na r memory 8 bytes per hash.
   - Immediate File Cleanup: Task sesh howar shathe shathe worker er temp file read kore flush
     kore delete kore dewa hoy, disk space shobshomoy bounded thake.

3. KIVABE NOTUN PROJECT E INTEGRATE KORBEN? (Universal Workflows)

   Workflow A: Direct Big-List Stream (1-Line Execution)
   -----------------------------------------------------
   engine, _ := quantum_engine.New(cfg)
   summary, err := engine.RunFileStream(ctx, "huge_domains.txt", func(line string, idx int) quantum_engine.Task {
       return quantum_engine.Task{
           ID:      fmt.Sprintf("task_%d", idx),
           Command: fmt.Sprintf("./my_worker -target %s -out /tmp/out_%d.txt", line, idx),
       }
   })

   Workflow B: Item-by-Sources Model (SubX Pattern)
   -------------------------------------------------
   Ekta domain er jonno 70 ta source ekshathe parallel tmux session e run kora:
   sources := []quantum_engine.SourceWorker{
       {Name: "crtsh", BuildCommand: func(dom, out string) string { return fmt.Sprintf("./worker -s crtsh -d %s -o %s", dom, out) }},
       {Name: "alienvault", BuildCommand: func(dom, out string) string { return fmt.Sprintf("./worker -s alienvault -d %s -o %s", dom, out) }},
   }
   summary, err := engine.RunItemSourcesStream(ctx, "domains.txt", sources)

   Workflow C: Batch File Streaming (RevIP Pattern)
   ------------------------------------------------
   summary, err := engine.RunBatchFileStream(ctx, "domains.txt", 50, func(batch quantum_engine.BatchChunk) quantum_engine.Task {
       return quantum_engine.Task{
           ID:      batch.ID,
           Command: fmt.Sprintf("./revip -worker -worker-file %s -worker-out /tmp/out_%s.txt", batch.FilePath, batch.ID),
       }
   })
*/
package quantum_engine
