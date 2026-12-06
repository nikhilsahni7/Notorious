import { Fingerprint, GitBranch, Link2, Phone, ScanLine } from "lucide-react";

export const linkedStages = [
  { name: "Direct matches", title: "Looking for direct matches", detail: "The searched number appears in Mobile or Alternate number.", icon: Phone },
  { name: "Shared master ID", title: "Checking shared master IDs", detail: "These records share a master ID with a direct match.", icon: Fingerprint },
  { name: "Linked phones", title: "Checking linked phone numbers", detail: "A phone number on an earlier match also appears on these records.", icon: Link2 },
  { name: "Linked master IDs", title: "Checking linked master IDs", detail: "These records share a master ID with a linked phone match.", icon: GitBranch },
  { name: "Matching details", title: "Checking matching details", detail: "The name, father’s name and address match a direct record.", icon: ScanLine },
];
