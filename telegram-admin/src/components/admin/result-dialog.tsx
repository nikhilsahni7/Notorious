import { useAdmin } from "./controller";
import { X } from "lucide-react";

export function ResultDialog() {
  const { result, setResult } = useAdmin();
  return (
    <>
      {result !== null && (
        <div
          className="modal-layer"
          role="presentation"
          onMouseDown={() => setResult(null)}
        >
          <section
            className="modal result-modal"
            role="dialog"
            aria-modal="true"
            aria-label="Search result"
            onMouseDown={(e) => e.stopPropagation()}
          >
            <div className="modal-head">
              <div>
                <p className="eyebrow">SEARCH HISTORY</p>
                <h2>Retained result</h2>
              </div>
              <button
                className="icon-btn"
                onClick={() => setResult(null)}
                aria-label="Close"
              >
                <X size={18} />
              </button>
            </div>
            <p className="muted">
              This view is recorded in the activity log. Results are available
              only while retained.
            </p>
            <div className="result-list">
              {(result.hits?.hits || []).map((hit, index) => (
                <article className="result-card" key={index}>
                  <h3>Record {index + 1}</h3>
                  <dl>
                    {Object.entries(hit._source)
                      .filter(
                        ([, value]) =>
                          value !== null && value !== "" && value !== 0,
                      )
                      .map(([key, value]) => (
                        <div key={key}>
                          <dt>
                            {key === "id"
                              ? "Document number"
                              : key === "fname"
                                ? "Father’s name"
                                : key === "alt"
                                  ? "Alternate phone"
                                  : key.replaceAll("_", " ")}
                          </dt>
                          <dd>{String(value)}</dd>
                        </div>
                      ))}
                  </dl>
                </article>
              ))}
            </div>
          </section>
        </div>
      )}
    </>
  );
}
