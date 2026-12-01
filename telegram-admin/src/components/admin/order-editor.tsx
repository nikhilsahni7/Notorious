import { useAdmin } from "./controller";
import { X } from "lucide-react";
import { inr } from "@/lib/api";

export function OrderEditor() {
  const {
    orderEditor,
    setOrderEditor,
    orderInput,
    setOrderInput,
    plans,
    orderAction,
  } = useAdmin();
  return (
    <>
      {orderEditor && (
        <div
          className="modal-layer"
          role="presentation"
          onMouseDown={() => setOrderEditor(null)}
        >
          <section
            className="modal"
            role="dialog"
            aria-modal="true"
            aria-label={
              orderEditor.action === "reject"
                ? "Reject payment"
                : "Change request plan"
            }
            onMouseDown={(e) => e.stopPropagation()}
          >
            <div className="modal-head">
              <div>
                <p className="eyebrow">REQUEST #{orderEditor.order.id}</p>
                <h2>
                  {orderEditor.action === "reject"
                    ? "Reject payment"
                    : "Change request plan"}
                </h2>
              </div>
              <button
                className="icon-btn"
                onClick={() => setOrderEditor(null)}
                aria-label="Close"
              >
                <X size={18} />
              </button>
            </div>
            <form
              className="stack"
              onSubmit={(e) => {
                e.preventDefault();
                const value = orderInput.trim();
                if (!value) return;
                const current = orderEditor;
                setOrderEditor(null);
                orderAction(
                  current.order,
                  current.action,
                  current.action === "reject"
                    ? { reason: value }
                    : { new_plan: value },
                );
              }}
            >
              {orderEditor.action === "reject" ? (
                <label className="field">
                  Reason shown to the customer
                  <input
                    autoFocus
                    required
                    minLength={3}
                    maxLength={200}
                    value={orderInput}
                    onChange={(e) => setOrderInput(e.target.value)}
                    placeholder="e.g. Reference not found"
                  />
                </label>
              ) : (
                <label className="field">
                  Correct plan
                  <select
                    required
                    value={orderInput}
                    onChange={(e) => setOrderInput(e.target.value)}
                  >
                    <option value="">Select an active plan</option>
                    {plans
                      .filter((p) => p.active)
                      .map((p) => (
                        <option key={p.name} value={p.name}>
                          {p.name} · {inr(p.price_inr)}
                        </option>
                      ))}
                  </select>
                </label>
              )}
              <p className="muted">
                {orderEditor.action === "reject"
                  ? "The customer will receive this reason."
                  : "The order will use the selected plan’s current terms. Verify the payment before approving."}
              </p>
              <button className="btn primary wide">Continue</button>
            </form>
          </section>
        </div>
      )}
    </>
  );
}
