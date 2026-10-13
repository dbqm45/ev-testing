/**
 * Port domenowy `OcppTransport` (context-map.md R7, ADR-0002).
 *
 * Operuje wylacznie pojeciami domeny: domena nie wie, ze pod spodem jest WebSocket, nie zna
 * `connectorId` ani nazw statusow protokolu. Zaden import pakietu OCPP (np. `ocpp-rpc`) nie
 * trafia do tego pliku - importy sa dozwolone tylko w `src/adapters/ocpp/**` (FF-1).
 *
 * Ten plik zawiera jedynie kontrakt i fabryke referencyjna "not implemented", uzywana przez
 * testy kontraktowe do czasu powstania pierwszego adaptera (SP-0).
 */

/** Odnosnik do punktu styku z CPMS pod testem - szczegoly transportu (TLS, naglowki) zyja w adapterze. */
export interface CpmsEndpointRef {
  readonly url: string;
}

/** Nazwa akcji OCPP jako dana, nie jako zachowanie (R6) - np. "BootNotification", "StartTransaction". */
export interface OcppAction {
  readonly name: string;
}

/** Ladunek komunikatu - typ generowany ze schematow OCA w adapterze; tu nieprzezroczysty rekord. */
export type OcppPayload = Readonly<Record<string, unknown>>;

/** Wynik wywolania: odpowiedz albo odrzucenie z powodem (zgodnie z konwencja "wynik, nie wyjatek"). */
export type OcppCallResult =
  | { readonly ok: true; readonly value: OcppPayload }
  | { readonly ok: false; readonly reason: string };

export type IncomingCallHandler = (
  action: OcppAction,
  payload: OcppPayload,
) => Promise<OcppCallResult>;

/**
 * Port uzywany przez Symulacje floty do rozmowy z CPMS pod testem (R5/R7).
 * Implementacje (adaptery) zyja w `src/adapters/ocpp/**`.
 */
export interface OcppTransport {
  connect(endpoint: CpmsEndpointRef): Promise<void>;
  disconnect(): Promise<void>;
  sendCall(action: OcppAction, payload: OcppPayload): Promise<OcppCallResult>;
  onIncomingCall(handler: IncomingCallHandler): void;
}

const NOT_IMPLEMENTED = 'not implemented';

/**
 * Fabryka referencyjna dla testow kontraktowych - zaden adapter nie istnieje jeszcze w tym kroku
 * (docs/project/06-delivery/001-szkielet-repo.md), wiec kazda metoda sygnalizuje brak implementacji.
 */
export function createNotImplementedOcppTransport(): OcppTransport {
  return {
    connect() {
      return Promise.reject(new Error(NOT_IMPLEMENTED));
    },
    disconnect() {
      return Promise.reject(new Error(NOT_IMPLEMENTED));
    },
    sendCall() {
      return Promise.reject(new Error(NOT_IMPLEMENTED));
    },
    onIncomingCall() {
      throw new Error(NOT_IMPLEMENTED);
    },
  };
}
