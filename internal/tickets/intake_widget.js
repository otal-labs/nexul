// The intake form's widget (ADR 0300): a Feedback button on the team's own site that sends a report with the page's
// address and, when the reader agrees in the browser's own prompt, a screenshot of the tab.
(() => {
  // A page's own markup can shadow document.currentScript with a named element; only this script's tag says where reports go.
  const script = document.currentScript;
  if (!(script instanceof HTMLScriptElement) || !/\/widget\.js(\?.*)?$/.test(script.src)) return;
  const action = script.src.replace(/\/widget\.js(\?.*)?$/, "") + "?via=widget";
  const host = document.createElement("div");
  const root = host.attachShadow({ mode: "open" });
  root.innerHTML = `<style>
__TOKENS__
:host{all:initial}
*{box-sizing:border-box;font:14px/1.5 var(--font-sans-stack)}
.open,.send,.cancel{border:0;border-radius:6px;padding:8px 14px;min-height:44px;cursor:pointer;font-weight:500}
.open{position:fixed;right:16px;bottom:16px;z-index:2147483647;background:var(--primary);color:var(--primary-foreground);box-shadow:var(--shadow-elevated)}
dialog{border:1px solid var(--border);border-radius:8px;padding:20px;width:min(420px,calc(100vw - 32px));background:var(--card);color:var(--foreground)}
dialog::backdrop{background:color-mix(in oklab,var(--background) 60%,transparent)}
form{display:grid;gap:12px}
h2{margin:0;font-size:16px;font-weight:600;overflow-wrap:anywhere}
label{display:grid;gap:4px;font-size:13px;font-weight:500}
label.check{display:flex;align-items:center;gap:8px;font-weight:400;min-height:44px}
input:not([type=checkbox]),textarea{font:inherit;font-size:16px;color:inherit;background:transparent;border:1px solid var(--input);border-radius:6px;padding:8px 10px;min-height:44px;width:100%}
textarea{min-height:100px;resize:vertical}
.msg{margin:0;font-size:13px}
.row{display:flex;justify-content:flex-end;gap:8px}
.send{background:var(--primary);color:var(--primary-foreground)}
.cancel{background:transparent;color:inherit}
:focus-visible{outline:2px solid currentColor;outline-offset:2px}
</style>
<button class="open" type="button">Feedback</button>
<dialog aria-labelledby="t"><form>
<h2 id="t" dir="auto"></h2>
<label>Title<input name="title" dir="auto" required maxlength="200"></label>
<label>Description<textarea name="description" dir="auto" maxlength="10000"></textarea></label>
<label>Email, if you want a reply<input name="email" type="email" maxlength="254" autocomplete="email"></label>
<label class="check"><input name="shot" type="checkbox">Attach a screenshot of this page</label>
<p class="msg" role="status"></p>
<div class="row"><button class="cancel" type="button">Close</button><button class="send" type="submit">Send</button></div>
</form></dialog>`;
  const dialog = root.querySelector("dialog");
  const form = root.querySelector("form");
  const msg = root.querySelector(".msg");
  root.querySelector("h2").textContent = __TITLE__;
  let sending = false;
  root.querySelector(".open").addEventListener("click", () => {
    if (!sending) msg.textContent = "";
    dialog.showModal();
  });
  root.querySelector(".cancel").addEventListener("click", () => dialog.close());
  // The site sees these keys as pressed on this element, not in a field, so its one-key shortcuts would run while the reader types.
  for (const type of ["keydown", "keypress", "keyup"]) host.addEventListener(type, (event) => event.stopPropagation());

  // One frame of the tab the reader picks in the browser's prompt, as a JPEG small enough for the form's 2 MB cap.
  const screenshot = async () => {
    const stream = await navigator.mediaDevices.getDisplayMedia({ video: true, preferCurrentTab: true });
    try {
      const video = document.createElement("video");
      video.srcObject = stream;
      video.muted = true;
      await video.play();
      const scale = Math.min(1, 1600 / video.videoWidth);
      const canvas = document.createElement("canvas");
      canvas.width = Math.round(video.videoWidth * scale);
      canvas.height = Math.round(video.videoHeight * scale);
      canvas.getContext("2d").drawImage(video, 0, 0, canvas.width, canvas.height);
      return await new Promise((done) => canvas.toBlob(done, "image/jpeg", 0.8));
    } finally {
      stream.getTracks().forEach((track) => track.stop());
    }
  };

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (sending) return;
    sending = true;
    const fields = new FormData(form);
    const data = new FormData();
    for (const name of ["title", "description", "email"]) data.set(name, fields.get(name));
    data.set("page_url", location.href);
    msg.textContent = "Sending…";
    let note = "";
    if (fields.get("shot")) {
      dialog.close();
      try {
        const shot = await screenshot();
        if (shot) data.append("files", shot, "screenshot.jpg");
      } catch {
        note = " No screenshot was taken.";
      }
      dialog.showModal();
    }
    try {
      const res = await fetch(action, { method: "POST", body: data, credentials: "omit" });
      msg.textContent = res.ok ? "Thanks, your report was sent." + note : await res.text();
      if (res.ok) form.reset();
    } catch {
      msg.textContent = "The report could not be sent; try again.";
    } finally {
      sending = false;
    }
  });
  document.body.appendChild(host);
})();
