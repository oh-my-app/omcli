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
  ["M\tREADME.md\nM\tsrc/core.sh", "head", false],
  ["D\tREADME.md", "head", false],
  ["M\tRELEASING.md", "stale", false],
  ["error", "head", false],
  ["", "head", false]
].each do |changes, head, docs|
  ok, output = run_step(mock_git + scope.fetch("run"), "BASE" => "base", "HEAD_SHA" => head, "CHANGES" => changes)
  raise "unexpected scope for #{changes.inspect}" unless ok && output == (docs ? "docs_only=true" : "")
end

gate = pr.fetch("test").fetch("steps").last.fetch("run")
%w[success failure cancelled skipped].product(%w[success failure cancelled skipped], %w[true false]).each do |linux, mac, docs|
  ok, = run_step(gate, "PORTABLE" => linux, "MACOS" => mac, "DOCS_ONLY" => docs)
  expected = linux == "success" && (mac == "success" || (mac == "skipped" && docs == "true"))
  raise "incorrect PR gate for #{[linux, mac, docs]}" unless ok == expected
end

release = jobs("beta")
raise unless release.select { |_, job| job["runs-on"] == "macos-26" }.keys == ["package"]
raise unless release.fetch("beta").fetch("needs").sort == %w[package prepare]
raise unless release.fetch("test").fetch("needs").sort == %w[package posix-shell prepare security]
raise unless release.fetch("promote").fetch("needs").sort == %w[beta prepare security test]
steps = release.fetch("package").fetch("steps")
raise unless steps.count { |step| step["run"]&.include?("make -j3 build") } == 1
raise unless steps.any? { |step| !step["if"] && step["run"]&.include?("OMCLI_PLATFORM_ONLY=1 sh tests/test.sh") }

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
