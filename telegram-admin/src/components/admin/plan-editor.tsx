import { useAdmin } from "./controller";
import { X } from "lucide-react";

export function PlanEditor() {
  const { planForm, setPlanForm, oldPlan, openDialog, mutate } = useAdmin();
  return (
    <>
      {planForm && (
        <div
          className="modal-layer"
          role="presentation"
          onMouseDown={() => setPlanForm(null)}
        >
          <section
            className="modal"
            role="dialog"
            aria-modal="true"
            aria-label="Plan editor"
            onMouseDown={(e) => e.stopPropagation()}
          >
            <div className="modal-head">
              <div>
                <p className="eyebrow">PLANS</p>
                <h2>{oldPlan ? "Edit plan" : "Create plan"}</h2>
              </div>
              <button
                className="icon-btn"
                onClick={() => setPlanForm(null)}
                aria-label="Close"
              >
                <X size={18} />
              </button>
            </div>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                openDialog({
                  title: oldPlan ? "Save plan changes?" : "Create this plan?",
                  body: "Existing payment requests and active user allowances retain their original terms.",
                  confirm: "Save plan",
                  run: async () => {
                    await mutate(
                      oldPlan
                        ? "plans/" + encodeURIComponent(oldPlan)
                        : "plans",
                      planForm,
                      oldPlan ? "PUT" : "POST",
                    );
                    setPlanForm(null);
                  },
                });
              }}
              className="stack"
            >
              <label className="field">
                Plan name
                <input
                  required
                  pattern="[A-Za-z0-9_-]{1,32}"
                  value={planForm.name}
                  onChange={(e) =>
                    setPlanForm({ ...planForm, name: e.target.value })
                  }
                  placeholder="e.g. Starter"
                />
                <small>
                  Letters, numbers, hyphens and underscores; no spaces.
                </small>
              </label>
              <div className="form-grid">
                <label className="field">
                  Price (INR)
                  <input
                    required
                    type="number"
                    min="1"
                    value={planForm.price_inr}
                    onChange={(e) =>
                      setPlanForm({
                        ...planForm,
                        price_inr: Number(e.target.value),
                      })
                    }
                  />
                </label>
                <label className="field">
                  Searches per day
                  <input
                    required
                    type="number"
                    min="1"
                    value={planForm.daily_limit}
                    onChange={(e) =>
                      setPlanForm({
                        ...planForm,
                        daily_limit: Number(e.target.value),
                      })
                    }
                  />
                </label>
              </div>
              <label className="field">
                Validity in days
                <input
                  required
                  type="number"
                  min="1"
                  value={planForm.days}
                  onChange={(e) =>
                    setPlanForm({ ...planForm, days: Number(e.target.value) })
                  }
                />
              </label>
              <label className="check">
                <input
                  type="checkbox"
                  checked={planForm.active}
                  onChange={(e) =>
                    setPlanForm({ ...planForm, active: e.target.checked })
                  }
                />{" "}
                Available to customers
              </label>
              <button className="btn primary wide">Continue</button>
            </form>
          </section>
        </div>
      )}
    </>
  );
}
