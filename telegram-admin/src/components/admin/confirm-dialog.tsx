import { useAdmin } from "./controller";
import { X } from "lucide-react";

export function ConfirmDialog() {
  const { dialog, setDialog, dialogError, setDialogError, busy, confirm } =
    useAdmin();
  return (
    <>
      {dialog && (
        <div className="modal-layer high" role="presentation">
          <section
            className="modal confirm"
            role="alertdialog"
            aria-modal="true"
            aria-label={dialog.title}
          >
            <div className="modal-head">
              <h2>{dialog.title}</h2>
              <button
                className="icon-btn"
                aria-label="Close"
                onClick={() => setDialog(null)}
              >
                <X size={18} />
              </button>
            </div>
            <p className="muted">{dialog.body}</p>
            {dialogError && (
              <div className="notice error" role="alert">
                {dialogError}
              </div>
            )}
            <div className="actions end">
              <button
                className="btn"
                onClick={() => {
                  setDialog(null);
                  setDialogError("");
                }}
                disabled={busy}
              >
                Cancel
              </button>
              <button
                className="btn primary"
                onClick={() => void confirm()}
                disabled={busy}
              >
                {busy ? "Saving…" : dialog.confirm}
              </button>
            </div>
          </section>
        </div>
      )}
    </>
  );
}
