$ErrorActionPreference = 'Stop'
$root = (Get-Location).Path
$dispatchPath = Join-Path $root 'internal/governance/dispatch.go'
$mainPath = Join-Path $root 'cmd/server/main.go'
if (!(Test-Path $dispatchPath) -or !(Test-Path $mainPath)) { throw 'Run this script from the SisFlow repository root.' }

$sourceRoot = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$targets = @(
  @('cmd/server/governance_ai_executor.go', (Join-Path $root 'cmd/server/governance_ai_executor.go')),
  @('cmd/server/governance_ai_executor_test.go', (Join-Path $root 'cmd/server/governance_ai_executor_test.go')),
  @('internal/governance/dispatch_dynamic.go', (Join-Path $root 'internal/governance/dispatch_dynamic.go')),
  @('internal/governance/dispatch_dynamic_test.go', (Join-Path $root 'internal/governance/dispatch_dynamic_test.go')),
  @('internal/governance/dispatch_registry_test.go', (Join-Path $root 'internal/governance/dispatch_registry_test.go'))
)
foreach ($item in $targets) {
  $source = Join-Path $sourceRoot $item[0]
  if (!(Test-Path $source)) { throw "Installer source file is missing: $source" }
  $samePath = [IO.Path]::GetFullPath($source) -eq [IO.Path]::GetFullPath($item[1])
  if ((Test-Path $item[1]) -and !$samePath) { throw "Refusing to overwrite existing file: $($item[1])" }
}

$dispatch = [IO.File]::ReadAllText($dispatchPath)
$oldStruct = @'
type ExecutorRegistry struct {
	mu        sync.RWMutex
	executors map[string]Executor
}
'@
$newStruct = @'
type ExecutorRegistry struct {
	mu              sync.RWMutex
	executors       map[string]Executor
	defaultExecutor Executor
}
'@
$structAt = $dispatch.IndexOf($oldStruct)
if ($structAt -lt 0 -or $dispatch.IndexOf($oldStruct, $structAt + $oldStruct.Length) -ge 0) { throw 'dispatch.go: ExecutorRegistry structure does not match expected source; no files changed.' }
$dispatch = $dispatch.Replace($oldStruct, $newStruct)

$oldLookup = @'
func (r *ExecutorRegistry) lookup(participantID string) (Executor, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.executors[participantID]
	return e, ok
}
'@
$newLookup = @'
// RegisterDefault installs the universal server-side executor used for active
// AI participants discovered from their pinned Organization Graphs.
func (r *ExecutorRegistry) RegisterDefault(executor Executor) error {
	if r == nil || executor == nil {
		return fmt.Errorf("executor registry and default executor are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.defaultExecutor != nil {
		return fmt.Errorf("default executor already registered")
	}
	r.defaultExecutor = executor
	return nil
}

func (r *ExecutorRegistry) hasDefault() bool {
	if r == nil { return false }
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.defaultExecutor != nil
}

func (r *ExecutorRegistry) lookup(participantID string) (Executor, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.executors[participantID]
	if !ok && r.defaultExecutor != nil {
		e, ok = r.defaultExecutor, true
	}
	return e, ok
}
'@
$lookupAt = $dispatch.IndexOf($oldLookup)
if ($lookupAt -lt 0 -or $dispatch.IndexOf($oldLookup, $lookupAt + $oldLookup.Length) -ge 0) { throw 'dispatch.go: lookup method does not match expected source; no files changed.' }
$dispatch = $dispatch.Replace($oldLookup, $newLookup)

$oldIDs = @'
	ids := e.Executors.participantIDs()
	if len(ids) == 0 {
		return ErrNoDispatchableAssignment
	}
'@
$newIDs = @'
	ids := e.Executors.participantIDs()
	if e.Executors.hasDefault() {
		discovered, err := e.discoverAIAssignees(ctx)
		if err != nil { return err }
		ids = append(ids, discovered...)
		sort.Strings(ids)
		ids = compactParticipantIDs(ids)
	}
	if len(ids) == 0 {
		return ErrNoDispatchableAssignment
	}
'@
$idsAt = $dispatch.IndexOf($oldIDs)
if ($idsAt -lt 0 -or $dispatch.IndexOf($oldIDs, $idsAt + $oldIDs.Length) -ge 0) { throw 'dispatch.go: DispatchOnce participant selection does not match expected source; no files changed.' }
$dispatch = $dispatch.Replace($oldIDs, $newIDs)

$main = [IO.File]::ReadAllText($mainPath)
$startToken = "`tgovernanceExecutors := governance.NewExecutorRegistry()"
$endToken = "`tvar aiModelResolver ai.RoleModelResolver"
$start = $main.IndexOf($startToken)
$end = $main.IndexOf($endToken, $start)
if ($start -lt 0 -or $end -lt 0 -or $end -le $start) { throw 'main.go: Governance Dispatch initialization block not found; no files changed.' }
$mainWithoutBlock = $main.Remove($start, $end - $start)
$insertToken = "`taiContextBuilder := &ai.ContextBuilder{DB: db}"
$insertAt = $mainWithoutBlock.IndexOf($insertToken)
if ($insertAt -lt 0 -or $mainWithoutBlock.IndexOf($insertToken, $insertAt + $insertToken.Length) -ge 0) { throw 'main.go: AI context initialization anchor is ambiguous; no files changed.' }
$insertBlock = @'
	governanceExecutors := governance.NewExecutorRegistry()
	if err := governanceExecutors.Register("sissy", learningRuntimeGovernanceExecutor{app: app}); err != nil {
		log.Fatalf("register Learning Runtime governance executor: %v", err)
	}
	if db != nil && aiRoleResolver != nil && aiService.Enabled() {
		if err := governanceExecutors.RegisterDefault(governanceAIExecutor{
			graphs: governance.NewGraphStore(db), roles: aiRoleResolver,
			prompts: aiPrompts, service: aiService,
		}); err != nil {
			log.Fatalf("register universal Governance AI executor: %v", err)
		}
	}
	governanceDispatch := governance.NewDispatchEngine(db, governanceExecutors)
	if db != nil {
		go func() {
			if err := governanceDispatch.Run(context.Background(), 2*time.Second); err != nil && err != context.Canceled {
				log.Printf("governance dispatch worker stopped: %v", err)
			}
		}()
	}
	mux.Handle("/api/v1/governance/", &httpapi.GovernanceHandler{DB: db, Dispatch: governanceDispatch, GraphSelection: cfg.Governance})

'@
$main = $mainWithoutBlock.Replace($insertToken, $insertBlock + $insertToken)

# All checks above are read-only. Back up the two existing files before writing.
foreach ($path in @($dispatchPath, $mainPath)) {
  $backup = "$path.universal-executor.bak"
  if (!(Test-Path $backup)) { Copy-Item $path $backup }
}
[IO.File]::WriteAllText($dispatchPath, $dispatch, [Text.UTF8Encoding]::new($false))
[IO.File]::WriteAllText($mainPath, $main, [Text.UTF8Encoding]::new($false))
foreach ($item in $targets) {
  $source = Join-Path $sourceRoot $item[0]
  if ([IO.Path]::GetFullPath($source) -ne [IO.Path]::GetFullPath($item[1])) {
    Copy-Item $source $item[1]
  }
}
Write-Host 'Universal Governance AI Executor installed. Backups: *.universal-executor.bak'
Write-Host 'Next: gofmt -w cmd/server/governance_ai_executor*.go internal/governance/dispatch_dynamic*.go internal/governance/dispatch.go cmd/server/main.go'
Write-Host 'Then: go test ./internal/governance ./internal/ai ./internal/httpapi ./cmd/server'
