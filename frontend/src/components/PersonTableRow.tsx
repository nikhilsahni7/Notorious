import { Person } from "@/types/person";
import { Check, Copy, MapPin } from "lucide-react";

interface PersonTableRowProps {
  readonly searchedPhone?: string;
  readonly person: Person;
  readonly index: number;
  readonly isCopied: boolean;
  readonly onCopy: (person: Person, index: number) => void;
}

const formatAddress = (address: string | undefined) => {
  if (!address) return "-";
  return address
    .replace(/!/g, ", ")
    .replace(/, ,/g, ",")
    .replace(/^,/g, "")
    .replace(/,$/g, "");
};

function AddressMapLink({ address, label }: { address: string | undefined; label: string }) {
  const query = formatAddress(address).trim();
  if (!query || !/[\p{L}\p{N}]/u.test(query)) return null;

  const url = new URL("https://www.google.com/maps/search/");
  url.searchParams.set("api", "1");
  url.searchParams.set("query", query);

  return (
    <a
      href={url.toString()}
      target="_blank"
      rel="noopener noreferrer"
      aria-label={`Search ${label} on Google Maps`}
      title="Search on Google Maps"
      className="inline-flex shrink-0 items-center justify-center rounded p-2 text-red-400 hover:bg-red-950/50 hover:text-red-300 focus-visible:outline focus-visible:outline-2 focus-visible:outline-red-300"
    >
      <MapPin className="h-5 w-5" aria-hidden="true" />
    </a>
  );
}

export function PersonTableRow({
  person, searchedPhone,
  index,
  isCopied,
  onCopy,
}: PersonTableRowProps) {
  const phoneCell = (value: string) => {
    const normalize = (phone: string) => phone.trim().replace(/^(?:\+?91[ -]?)(?=[6-9]\d{9}$)/, "");
    return value && searchedPhone && normalize(value) === normalize(searchedPhone)
      ? <mark className="rounded bg-cyan-950/80 px-1 py-0.5 text-cyan-100">{value}</mark>
      : value || "-";
  };
  return (
    <>
      {/* Mobile Card View */}
      <div className="md:hidden mb-4 rounded-lg overflow-hidden border border-gray-700 shadow-lg bg-[#0a1c38]">
        {/* Header: Name and Action */}
        <div className="bg-[#102846] p-3 flex justify-between items-start">
          <div>
            <div className="text-sm font-bold text-white">
              {person.name || "-"}
            </div>
            <div className="text-xs text-gray-400 mt-1">
              Father: {person.fname || "-"}
            </div>
          </div>
          <button
            onClick={() => onCopy(person, index)}
            className="bg-gray-700 hover:bg-gray-600 p-2 rounded transition-colors ml-2"
            title="Copy all data"
          >
            {isCopied ? (
              <Check className="h-4 w-4 text-green-400" />
            ) : (
              <Copy className="h-4 w-4 text-white" />
            )}
          </button>
        </div>

        {/* IDs Grid */}
        <div className="grid grid-cols-3 gap-1 bg-[#081a35] p-2 border-b border-gray-700">
          <div className="text-center">
            <div className="text-[10px] text-gray-500 uppercase">Master ID</div>
            <div className="text-xs text-white font-mono break-all">
              {person.id || "-"}
            </div>
          </div>
          <div className="text-center border-l border-gray-700">
            <div className="text-[10px] text-gray-500 uppercase">ID</div>
            <div className="text-xs text-white font-mono break-all">
              {person.oid || "-"}
            </div>
          </div>
          <div className="text-center border-l border-gray-700">
            <div className="text-[10px] text-gray-500 uppercase">Year</div>
            <div className="text-xs text-[#4299E1] font-bold">
              {person.year_of_registration || "-"}
            </div>
          </div>
        </div>

        {/* Contact Info */}
        <div className="grid grid-cols-1 gap-2 p-2">
          {/* Phones & Email */}
          <div className="grid grid-cols-3 gap-2">
            <div className="bg-[#17608b]/20 border border-[#17608b] rounded p-2 text-center flex flex-col justify-center">
              <div className="text-[10px] text-sky-300 uppercase mb-1">
                Mobile
              </div>
              <div className="text-xs text-white break-all">
                {phoneCell(person.mobile)}
              </div>
            </div>
            <div className="bg-[#20517f]/20 border border-[#20517f] rounded p-2 text-center flex flex-col justify-center">
              <div className="text-[10px] text-sky-300 uppercase mb-1">
                Alt Phone
              </div>
              <div className="text-xs text-white break-all">
                {phoneCell(person.alt)}
              </div>
            </div>
            <div className={`rounded p-2 text-center flex flex-col justify-center transition-all ${person.email ? 'bg-orange-500/10 border border-orange-500/30 text-orange-400' : 'bg-white/5 border border-white/10 text-white/40'}`}>
              <div className="text-[10px] uppercase mb-1 font-bold">
                Email
              </div>
              <div className={`text-xs break-all ${person.email ? 'text-white font-medium' : ''}`}>
                {person.email || "-"}
              </div>
            </div>
          </div>

          {/* Addresses */}
          <div className="space-y-2 mt-1">
            <div className="bg-[#164d72]/20 border border-[#164d72] rounded p-2">
              <div className="text-[10px] text-sky-300 uppercase mb-1 font-bold">
                Address
              </div>
              <div className="flex items-start gap-1">
                <div className="min-w-0 flex-1 text-xs text-white break-words">{formatAddress(person.address)}</div>
                <AddressMapLink address={person.address} label="address" />
              </div>
            </div>
            <div className="bg-[#164d72]/20 border border-[#164d72] rounded p-2">
              <div className="text-[10px] text-sky-300 uppercase mb-1 font-bold">
                Alt Address
              </div>
              <div className="flex items-start gap-1">
                <div className="min-w-0 flex-1 text-xs text-white break-words">{formatAddress(person.alt_address)}</div>
                <AddressMapLink address={person.alt_address} label="alternate address" />
              </div>
            </div>
          </div>
        </div>
      </div>

      {/* Desktop Grid View */}
      <div className="hidden md:grid grid-cols-[repeat(16,minmax(0,1fr))] gap-2 text-sm bg-white/5 hover:bg-white/10 transition-all duration-300 rounded-lg overflow-hidden border border-white/5 hover:border-white/15 hover:shadow-[0_4px_20px_rgba(0,0,0,0.25)] hover:-translate-y-[1px] transform">
        {/* Master ID */}
        <div className="col-span-1 bg-[#102846]/85 text-white p-2 flex items-center justify-center overflow-hidden min-w-0">
        <div className="break-all text-[11px] font-mono w-full text-center overflow-hidden">{person.id || "-"}</div>
      </div>

      {/* ID */}
      <div className="col-span-1 bg-[#102846]/85 text-white p-2 flex items-center justify-center overflow-hidden min-w-0">
        <div className="break-all text-[11px] font-mono w-full text-center overflow-hidden">{person.oid || "-"}</div>
      </div>

      {/* Name */}
      <div className="col-span-2 bg-[#102846]/85 text-white p-2 flex items-center overflow-hidden min-w-0">
        <div className="break-words text-[11px] w-full overflow-hidden">{person.name || "-"}</div>
      </div>

      {/* Father Name */}
      <div className="col-span-1 bg-[#102846]/85 text-white p-2 flex items-center justify-center overflow-hidden min-w-0">
        <div className="break-words text-[11px] text-center w-full overflow-hidden">
          {person.fname || "-"}
        </div>
      </div>

      {/* Mobile */}
      <div className="col-span-1 bg-[#17608b] text-white p-2 flex items-center justify-center overflow-hidden min-w-0">
        <div className="text-[11px] break-all w-full text-center overflow-hidden">{phoneCell(person.mobile)}</div>
      </div>

      {/* Alt Phone */}
      <div className="col-span-1 bg-[#20517f] text-white p-2 flex items-center justify-center overflow-hidden min-w-0">
        <div className="text-[11px] break-all w-full text-center overflow-hidden">{phoneCell(person.alt)}</div>
      </div>

      {/* Email */}
      <div className={`col-span-1 p-2 flex items-center justify-center text-[11px] overflow-hidden min-w-0 transition-colors ${person.email ? 'bg-[#164d72] text-white font-extrabold' : 'bg-white/5 text-white/40'}`}>
        <div className="text-center break-all w-full overflow-hidden">{person.email || "-"}</div>
      </div>

      {/* Address */}
      <div className="col-span-3 bg-[#164d72] text-white p-2 flex items-center overflow-hidden min-w-0">
        <div className="text-[11px] break-words min-w-0 flex-1">
          {formatAddress(person.address)}
        </div>
        <AddressMapLink address={person.address} label="address" />
      </div>

      {/* Alt Address */}
      <div className="col-span-3 bg-[#164d72] text-white p-2 flex items-center overflow-hidden min-w-0">
        <div className="text-[11px] break-words min-w-0 flex-1">
          {formatAddress(person.alt_address)}
        </div>
        <AddressMapLink address={person.alt_address} label="alternate address" />
      </div>

      {/* Year */}
      <div className="col-span-1 bg-[#4299E1] text-white p-2 flex items-center justify-center overflow-hidden min-w-0">
        <div className="font-semibold text-[11px]">
          {person.year_of_registration || "-"}
        </div>
      </div>

      {/* Action */}
      <div className="col-span-1 bg-gray-700/85 text-white p-2 flex items-center justify-center overflow-hidden min-w-0">
        <button
          onClick={() => onCopy(person, index)}
          className="hover:bg-gray-600 p-1 rounded transition-colors flex-shrink-0"
          title="Copy all data"
        >
          {isCopied ? (
            <Check className="h-3.5 w-3.5 text-green-400" />
          ) : (
            <Copy className="h-3.5 w-3.5" />
          )}
        </button>
      </div>
      </div>
    </>
  );
}
