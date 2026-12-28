# Exercise the actual workflow steps offline, without publishing or running helpers.
require "yaml"
require "tmpdir"
require "open3"

def jobs(name)
  YAML.safe_load_file(".github/workflows/#{name}.yml").fetch("jobs")
end

def run_step(script, env = {})
  Dir.mktmpdir do |dir|
    output = File.join(dir, "output")
    env = env.merge("GITHUB_OUTPUT" => output, "RUNNER_TEMP" => dir)
    _, _, result = Open3.capture3(env, "bash", "-eo", "pipefail", "-c", script, chdir: dir)
    return result.success?, File.exist?(output) ? File.read(output).strip : ""
  end
end

pr = jobs("tests")
scope = pr.fetch("scope").fetch("steps").last
raise unless scope.fetch("if").include?("head.repo.full_name == github.repository")
mock_git = <<~'BASH'
  git() {
    case "$2" in
      HEAD^1) echo base ;;
      HEAD^2) echo head ;;
      *) [[ "$CHANGES" != error ]] && printf '%s\n' "$CHANGES" ;;
    esac
  }
BASH
[
  ["M\tREADME.md\nM\tAGENTS.md", "head", true],
  ["M\tinternal/cli/ncdu.go\nM\tinternal/cli/sentry.go", "head", true],
  ["M\tinternal/cli/lockscreen.go", "head", false],
  ["M\tcmd/omcli-sidecar/main_darwin.go", "head", false],
  ["M\tinternal/cli/cli.go", "head", false],
  ["M\ttests/package.py", "head", false],
  ["M\tgo.mod", "head", false],
  ["M\tMakefile", "head", false],
  ["M\tREADME.md\nM\tsrc/core.sh", "head", false],
  ["D\tREADME.md", "head", false],
  ["M\tRELEASING.md", "stale", false],
  ["error", "head", false],
  ["", "head", false]
].each do |changes, head, docs|
  ok, output = run_step(mock_git + scope.fetch("run"), "BASE" => "base", "HEAD_SHA" => head, "CHANGES" => changes)
  raise "unexpected scope for #{changes.inspect}" unless ok && output == (docs ? "linux_only=true" : "")
end

gate = pr.fetch("test").fetch("steps").last.fetch("run")
%w[success failure cancelled skipped].product(%w[success failure cancelled skipped], %w[true false]).each do |linux, mac, docs|
  ok, = run_step(gate, "PORTABLE" => linux, "MACOS" => mac, "LINUX_ONLY" => docs)
  expected = linux == "success" && (mac == "success" || (mac == "skipped" && docs == "true"))
  raise "incorrect PR gate for #{[linux, mac, docs]}" unless ok == expected
end

release = jobs("beta")
[[pr, "linux"], [release, "package"]].each do |jobs, producer|
  raise unless jobs.select { |_, job| job["runs-on"] == "macos-26" }.keys == ["macos"]
  raise unless jobs.fetch(producer).fetch("runs-on") == "ubuntu-latest"
  mac = jobs.fetch("macos")
  raise unless mac.fetch("needs").include?(producer)
  raise unless mac.fetch("steps").any? { |step| step.dig("with", "artifact-ids") == "${{ needs.#{producer}.outputs.artifact }}" }
  raise unless mac.fetch("steps").last.fetch("run") == "python3 -I tests/package.py native"
  raise if mac.fetch("steps").any? { |step| step.to_s.match?(/setup-go|make build|go build/) }
  jobs.values.flat_map { |job| job.fetch("steps", []) }.each do |step|
    next unless step.dig("with", "repository") == "oh-my-infra/brew-ci"
    raise unless step.dig("with", "ref") == "621c6617d61a31229673464de1ca3776e7b1aba9"
  end
end
raise unless release.fetch("prepare").fetch("steps").last.dig("env", "VERSION_SCHEME") == "compact"
raise unless release.fetch("beta").fetch("needs").sort == %w[package prepare]
raise unless release.fetch("test").fetch("needs").sort == %w[linux macos package prepare security]
passed = release.fetch("test").fetch("steps").last.dig("env", "PASSED")
%w[linux macos package security].each { |job| raise unless passed.include?("needs.#{job}.result == 'success'") }
raise unless release.fetch("test").fetch("steps").size == 1
raise unless release.fetch("promote").fetch("needs").sort == %w[beta prepare security test]
steps = release.fetch("package").fetch("steps")
raise unless steps.count { |step| step["run"]&.include?("tests/package.py") && step.dig("env","MODE").include?("reused == 'true' && 'reuse'") } == 1
raise unless jobs("codeql").fetch("analyze").dig("strategy", "matrix", "include").map { |entry| entry["language"] }.sort == %w[actions go]

retry_step = steps.find { |step| step["id"] == "existing" }.fetch("run")
mock_gh = <<~'BASH'
  gh() {
    if [[ "$1" == api ]]; then
      [[ "$STATUS" == 200 ]] && return 0
      echo "gh: error (HTTP $STATUS)" >&2
      return 1
    fi
    [[ "$1 $2 $3" == 'release download beta' ]]
  }
BASH
%w[200 404 403 503].each do |status|
  ok, output = run_step(mock_gh + retry_step, "STATUS" => status, "GITHUB_REPOSITORY" => "test/fixture",
                        "RELEASE_JSON" => '{"beta_tag":"beta"}')
  raise "unsafe retry for #{status}" unless ok == %w[200 404].include?(status) &&
                                           output == (status == "200" ? "reused=true" : "")
end
puts "Workflow scope, gates and retry checks passed"
