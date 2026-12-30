$ErrorActionPreference = 'Stop'

$tab = [string][char]9
$policyPath = Join-Path (Get-Location) 'internal\policy\authorization_service.go'
$governancePath = Join-Path (Get-Location) 'internal\ai\governance_process_authorization.go'

foreach ($path in @($policyPath, $governancePath)) {
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "Required source file not found: $path"
    }
}

# Read/write without changing the existing line-ending convention.
$policy = [System.IO.File]::ReadAllText($policyPath)
$governance = [System.IO.File]::ReadAllText($governancePath)

# Refuse to run on a tree that is already patched or differs materially from
# the expected source. Each replacement must match exactly once.
function Replace-ExactlyOnce([string]$Text, [string]$Pattern, [string]$Replacement, [string]$Description) {
    $regex = [regex]::new($Pattern, [System.Text.RegularExpressions.RegexOptions]::Multiline)
    $matches = $regex.Matches($Text)
    if ($matches.Count -ne 1) {
        throw "$Description`: expected exactly one match, found $($matches.Count). No files have been written."
    }
    return $regex.Replace($Text, $Replacement, 1)
}

$policy = Replace-ExactlyOnce $policy '(?m)^func \(s \*AuthorizationService\) Authorize\(ctx context\.Context, principal AuthorizationPrincipal, command AuthorizationCommand\) \(AuthorizationServiceResult, error\) \{\r?\n[ \t]*db := s\.database\(\)' @'
func (s *AuthorizationService) Authorize(ctx context.Context, principal AuthorizationPrincipal, command AuthorizationCommand) (AuthorizationServiceResult, error) {
	if s == nil {
		return AuthorizationServiceResult{}, errors.New("authorization service database and Registry are required")
	}
	return s.AuthorizeWithResolvers(ctx, principal, command, s.SubjectResolver, s.ResourceResolver)
}

// AuthorizeWithResolvers runs the common authorization pipeline with trusted
// operation-specific identity resolvers. Rule-set resolution, fact providers,
// policy evaluation and audit remain on the shared AuthorizationService.
func (s *AuthorizationService) AuthorizeWithResolvers(ctx context.Context, principal AuthorizationPrincipal, command AuthorizationCommand, subjectResolver AuthorizationSubjectResolver, resourceResolver AuthorizationResourceResolver) (AuthorizationServiceResult, error) {
	db := s.database()
'@ 'AuthorizationService method entry'

$policy = Replace-ExactlyOnce $policy 'if s\.SubjectResolver == nil \|\| s\.ResourceResolver == nil \|\| s\.RuleSetResolver == nil' 'if subjectResolver == nil || resourceResolver == nil || s.RuleSetResolver == nil' 'resolver validation'
$policy = Replace-ExactlyOnce $policy 's\.SubjectResolver\.ResolveAuthorizationSubject\(ctx, principal, command\.SubjectRef\)' 'subjectResolver.ResolveAuthorizationSubject(ctx, principal, command.SubjectRef)' 'subject resolver call'
$policy = Replace-ExactlyOnce $policy 's\.ResourceResolver\.ResolveAuthorizationResource\(ctx, principal, subject, command\.ResourceRef\)' 'resourceResolver.ResolveAuthorizationResource(ctx, principal, subject, command.ResourceRef)' 'resource resolver call'

$governance = Replace-ExactlyOnce $governance '(?ms)^\s*service := \*a\.service\r?\n\s*service\.SubjectResolver = governancePreStartSubjectResolver\{db: a\.service\.DB\}\r?\n\s*service\.ResourceResolver = governancePreStartResourceResolver\{db: a\.service\.DB\}\r?\n\s*result, err := service\.Authorize\(ctx, policy\.AuthorizationPrincipal\{' @'
	result, err := a.service.AuthorizeWithResolvers(ctx, policy.AuthorizationPrincipal{
'@ 'workflow.start resolver routing'
$governance = Replace-ExactlyOnce $governance '(?m)^(\s*DecisionTypeID: \"governance.action\", Operation: \"workflow.start\", Scope: \"governance\",\r?\n\s*SubjectRef: string\(refRaw\), ResourceRef: string\(refRaw\),)\r?\n\s*\}\)' ('$1' + "`r`n" + $tab + '}, governancePreStartSubjectResolver{db: a.service.DB}, governancePreStartResourceResolver{db: a.service.DB})') 'workflow.start resolver arguments'

$governance = Replace-ExactlyOnce $governance '(?ms)^\s*service := \*a\.service\r?\n\s*service\.SubjectResolver = governanceInteractionSubjectResolver\{db: a\.service\.DB\}\r?\n\s*service\.ResourceResolver = governanceInteractionResourceResolver\{db: a\.service\.DB\}\r?\n\s*result, err := service\.Authorize\(ctx, policy\.AuthorizationPrincipal\{' @'
	result, err := a.service.AuthorizeWithResolvers(ctx, policy.AuthorizationPrincipal{
'@ 'processless resolver routing'
$governance = Replace-ExactlyOnce $governance '(?m)^(\s*DecisionTypeID: \"governance.action\", Operation: request.Operation, Scope: \"governance\",\r?\n\s*SubjectRef: string\(refRaw\), ResourceRef: string\(refRaw\),)\r?\n\s*\}\)' ('$1' + "`r`n" + $tab + '}, governanceInteractionSubjectResolver{db: a.service.DB}, governanceInteractionResourceResolver{db: a.service.DB})') 'processless resolver arguments'

# All transformations succeeded in memory; write only now.
[System.IO.File]::WriteAllText($policyPath, $policy)
[System.IO.File]::WriteAllText($governancePath, $governance)
Write-Host 'Resolver routing changes applied to the two source files.'
Write-Host 'Next: gofmt -w .\internal\policy\authorization_service.go .\internal\ai\governance_process_authorization.go'
