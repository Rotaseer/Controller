import { Terminal, type TermLine } from "./ui";
import type { CliSample } from "./types";

export const CLI_DOCS_URL = "https://github.com/RiseAgain-Digital/Rotaseer/blob/main/docs/cli.md";

// Splits a text block into terminal lines, dropping the trailing empty line.
export function outputLines(text: string, kind: TermLine["kind"] = "output"): TermLine[] {
  const lines = text.replace(/\n$/, "").split("\n");
  return lines.map((line) => ({ kind: line.startsWith("#") && kind === "output" ? "comment" : kind, text: line }));
}

// Breaks a long command after its flags so it fits a narrow screen, as a shell would accept it.
export function wrapCommand(command: string, width = 64): string {
  if (command.length <= width || command.includes("\n")) return command;
  const parts = command.split(/ (?=--?[a-z])/);
  const lines: string[] = [];
  for (const part of parts) {
    const last = lines[lines.length - 1];
    if (last !== undefined && last.length + part.length + 1 <= width) lines[lines.length - 1] = `${last} ${part}`;
    else lines.push(part);
  }
  return lines.join(" \\\n  ");
}

export function CliPage({ sample }: { sample: CliSample }) {
  const keygen = "rotaseer keygen -o demo.agekey";
  const encrypt = wrapCommand(sample.encryptCommand);
  const remote = [
    "rotaseer get-versions --source ClusterSecretSource/aws-prod prod/orders-db",
    "rotaseer put --source ClusterSecretSource/aws-prod -f new-value.json prod/orders-db",
  ];
  return (
    <>
      <header className="page-head">
        <h1 tabIndex={-1}>CLI</h1>
        <p>The rotaseer binary encrypts secret files on your machine, like sops, with age keys. The same binary converts ESO manifests and writes new versions to a provider. Nothing here talks to the server.</p>
      </header>
      <p className="doc-link"><a href={CLI_DOCS_URL}>Read the CLI reference on GitHub</a></p>

      <section aria-labelledby="cli-encrypt">
        <h2 id="cli-encrypt">Encrypt a file</h2>
        <p className="lede">Only values whose key matches the regex are encrypted. Keys, comments and layout stay readable, so a review diff still makes sense. A MAC over the whole file catches any edit made without the key.</p>

        <ol className="cli-steps">
          <li>
            <h3><span className="step-index">1</span>Create a key</h3>
            <p>The identity stays on your machine. Share only the recipient.</p>
            <Terminal label="Create a key" copy={keygen} lines={[{ kind: "command", text: keygen }, { kind: "output", text: sample.recipient }]} />
          </li>
          <li>
            <h3><span className="step-index">2</span>Encrypt the values</h3>
            <p>The file <code>{sample.file}</code> is replaced in place. Commit the encrypted file.</p>
            <Terminal label="Encrypt the values" copy={sample.encryptCommand} lines={[{ kind: "command", text: encrypt }]} />
            <div className="file-pair">
              <Terminal label={`${sample.file} before, sample values`} lines={outputLines(sample.plain)} />
              <Terminal label={`${sample.file} after`} lines={outputLines(sample.encrypted)} />
            </div>
          </li>
          <li>
            <h3><span className="step-index">3</span>Decrypt it</h3>
            <p>The output matches the file before encryption.</p>
            <Terminal label="Decrypt it" copy={sample.decryptCommand} lines={[{ kind: "command", text: sample.decryptCommand }, ...outputLines(sample.decrypted)]} />
          </li>
        </ol>
        <details className="identity">
          <summary>Show the demo identity</summary>
          <p>This key is public and only opens the sample above. Never publish a real identity.</p>
          <pre tabIndex={0} aria-label="Demo identity"><code>{sample.identity}</code></pre>
        </details>
        <p className="notes">The sample values are made up. The encrypted text changes every time the sample is made, because age wraps the data key with fresh randomness.</p>
      </section>

      <section aria-labelledby="cli-convert">
        <h2 id="cli-convert">Convert from ESO</h2>
        <p className="lede">Turns ExternalSecrets and stores into SyncedSecrets and sources. It prints what it could not convert, and <code>--strict</code> makes that an error.</p>
        <Terminal label="Convert" copy={sample.convert.command} lines={[{ kind: "command", text: sample.convert.command }]} />
        <div className="file-pair">
          <Terminal label="legacy.yaml, ESO" lines={outputLines(sample.convert.input)} />
          <Terminal label="rotaseer.yaml" lines={outputLines(sample.convert.output)} />
        </div>
        {sample.convert.issues.length > 0 && (
          <>
            <h3 className="panel-h3">Not converted</h3>
            <ul className="blockers">{sample.convert.issues.map((issue) => <li key={issue}>{issue}</li>)}</ul>
          </>
        )}
      </section>

      <section aria-labelledby="cli-remote">
        <h2 id="cli-remote">Write a new version</h2>
        <p className="lede">Reads the source from your current kube context and logs in to the provider with your own credentials. <code>get-versions</code> lists versions and dates. <code>put</code> prints the new version id. Neither prints a value.</p>
        <Terminal label="Remote stores" copy={remote.join("\n")} lines={remote.map((text) => ({ kind: "command", text: wrapCommand(text) }))} />
      </section>
    </>
  );
}
