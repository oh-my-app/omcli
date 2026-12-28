# Exercise the real workflow steps offline, without publishing.
require "yaml"
require "tmpdir"
require "open3"

def workflow(name)
  YAML.safe_load_file(".github/workflows/#{name}.yml")
end

def run_step(script, env = {})
  Dir.mktmpdir do |dir|
    output = File.join(dir, "output")
    env = env.merge("GITHUB_OUTPUT" => output, "RUNNER_TEMP" => dir)
    _, _, result = Open3.capture3(env, "bash", "-eo", "pipefail", "-c", script, chdir: dir)
    return result.success?, File.exist?(output) ? File.read(output).strip : ""
  end
end

pr = workflow("tests").fetch("jobs")
release = workflow("beta").fetch("jobs")
raise unless pr.keys == ["test"] && pr.dig("test", "env", "OMCLI_PACKAGE_LAYOUT") == "single"
raise unless workflow("beta").dig("env", "OMCLI_PACKAGE_LAYOUT") == "single"
raise unless pr["test"]["steps"].any? { |s| s["run"]&.include?("tests/package.py build") && s["run"].include?("tests/package.py reuse") }
[pr, release].each do |jobs|
  jobs.each do |name, job|
    next if name == "security" && job["uses"] == "./.github/workflows/codeql.yml"
    raise unless job["runs-on"] == "ubuntu-latest"
    job.fetch("steps").each do |step|
      next unless step.dig("with", "repository") == "oh-my-infra/brew-ci"
      raise unless step.dig("with", "ref") == "8743395065f167a0befab67e2b98cf3837ee3b74"
    end
  end
end
matrix = workflow("codeql").dig("jobs", "analyze", "strategy", "matrix", "include")
raise unless matrix.map { |entry| entry["language"] }.sort == %w[actions go]
raise unless matrix.all? { |entry| entry["os"] == "ubuntu-latest" }
raise unless release.dig("security", "with", "source_ref") == "${{ needs.prepare.outputs.candidate }}"
raise unless release.fetch("prepare").fetch("steps").last.dig("env", "VERSION_SCHEME") == "compact"
raise unless release.fetch("beta").fetch("needs").sort == %w[package prepare]
raise unless release["beta"]["steps"].any? { |s| s.dig("with", "artifact-ids") == "${{ needs.package.outputs.artifact }}" }
raise unless release.fetch("test").fetch("needs").sort == %w[linux package prepare security]
gate = release.fetch("test").fetch("steps").fetch(0)
raise unless gate.dig("env", "PASSED") == "${{ needs.linux.result == 'success' && needs.package.result == 'success' && needs.security.result == 'success' }}"
raise unless release["test"]["permissions"] == {"statuses" => "write"} && release["test"]["steps"].size == 1
%w[true false].each do |passed|
  ok, output = run_step('gh() { echo "$*" > "$GITHUB_OUTPUT"; }' + "\n" + gate.fetch("run"),
                        "PASSED" => passed, "CANDIDATE" => "fixture", "GITHUB_REPOSITORY" => "test/repo")
  raise unless ok == (passed == "true") && output.include?("statuses/fixture") &&
               output.include?("state=#{ok ? 'success' : 'failure'}") && output.include?("context=test")
end
raise unless release.fetch("promote").fetch("needs").sort == %w[beta prepare security test]
{"beta" => "staging", "promote" => "production"}.each do |job, environment|
  commands = release[job]["steps"].filter_map { |step| step["run"] }
  raise unless commands.last(2) == ["python3 .release-automation/scripts/fast_release.py #{job}",
                                    "python3 .release-automation/scripts/sentry_release.py #{environment}"]
end
steps = release.fetch("package").fetch("steps")
raise unless steps.count { |step| step["run"]&.include?("tests/package.py") && step.dig("env","MODE").include?("reused == 'true' && 'reuse'") } == 1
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
puts "Linux workflow, candidate status, Sentry and retry checks passed"
