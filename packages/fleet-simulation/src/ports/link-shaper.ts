/**
 * Port domenowy `LinkShaper` (context-map.md R8).
 *
 * Domena zapisuje warunki lacza jako **deklarowane**, a sposob ich wywolania (Toxiproxy,
 * tc/netem, eBPF pozniej) jest wymiennym adapterem. Ten plik zawiera jedynie kontrakt i fabryke
 * referencyjna "not implemented", uzywana przez testy kontraktowe do czasu powstania adaptera.
 */

/** Identyfikator lacza (np. grupa ladowarek za jednym proxy Toxiproxy). */
export type LinkId = string;

/** Deklarowane warunki lacza (virtual-charger-fleet.md: VO `LinkConditions`, podzbior pol MVP). */
export interface LinkConditions {
  readonly latencyMs?: number;
  readonly jitterMs?: number;
  readonly packetLossRatio?: number;
  readonly disconnected?: boolean;
}

/**
 * Port uzywany przez Symulacje floty do wstrzykiwania warunkow sieciowych (R8).
 * Implementacje (adaptery) zyja poza tym plikiem, np. w przyszlym `src/adapters/link-shaping/**`.
 */
export interface LinkShaper {
  apply(linkId: LinkId, conditions: LinkConditions): Promise<void>;
  clear(linkId: LinkId): Promise<void>;
}

const NOT_IMPLEMENTED = 'not implemented';

/**
 * Fabryka referencyjna dla testow kontraktowych - zaden adapter nie istnieje jeszcze w tym kroku
 * (docs/project/06-delivery/001-szkielet-repo.md), wiec kazda metoda sygnalizuje brak implementacji.
 */
export function createNotImplementedLinkShaper(): LinkShaper {
  return {
    apply() {
      return Promise.reject(new Error(NOT_IMPLEMENTED));
    },
    clear() {
      return Promise.reject(new Error(NOT_IMPLEMENTED));
    },
  };
}
