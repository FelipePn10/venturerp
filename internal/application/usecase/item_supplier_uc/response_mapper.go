package item_supplier_uc

import (
	"time"

	"github.com/FelipePn10/panossoerp/internal/application/dto/response"
	"github.com/FelipePn10/panossoerp/internal/domain/item_supplier/entity"
)

func toItemPreferredSupplierResponse(s *entity.ItemPreferredSupplier) *response.ItemPreferredSupplierResponse {
	if s == nil {
		return nil
	}
	return &response.ItemPreferredSupplierResponse{ID: s.ID, EnterpriseID: s.EnterpriseID, ItemCode: s.ItemCode, SupplierCode: s.SupplierCode, Mask: s.Mask, Ranking: s.Ranking, SupplierItemCode: s.SupplierItemCode, SupplierDescription: s.SupplierDescription, UOM: s.UOM, XMLUOM: s.XMLUOM, ConversionFactor: s.ConversionFactor, PackageQuantity: s.PackageQuantity, IsPreferred: s.IsPreferred, SupplierUF: s.SupplierUF, ClassificationID: s.ClassificationID, ClassificationDate: s.ClassificationDate, ClassificationGrade: s.ClassificationGrade, DirectBilling: s.DirectBilling, ThirdPartyOrder: s.ThirdPartyOrder, IgnoreAvgCostAddition: s.IgnoreAvgCostAddition, Ecommerce: s.Ecommerce, Barcode: s.Barcode, Notes: s.Notes, ValidFrom: s.ValidFrom, ValidUntil: s.ValidUntil, LeadTimeDays: s.LeadTimeDays, MinOrderQty: s.MinOrderQty, OrderMultiple: s.OrderMultiple, QuotaPercent: s.QuotaPercent, Blocked: s.Blocked, BlockedReason: s.BlockedReason, BlockedAt: s.BlockedAt, BlockedBy: s.BlockedBy, Situacao: s.Situacao(time.Now()), IsActive: s.IsActive, CreatedAt: s.CreatedAt, CreatedBy: s.CreatedBy, UpdatedAt: s.UpdatedAt}
}
func toItemPreferredSupplierResponses(x []*entity.ItemPreferredSupplier) []*response.ItemPreferredSupplierResponse {
	out := make([]*response.ItemPreferredSupplierResponse, 0, len(x))
	for _, s := range x {
		out = append(out, toItemPreferredSupplierResponse(s))
	}
	return out
}
func toQualityResponse(q *entity.QualityReport) *response.ItemSupplierQualityReportResponse {
	if q == nil {
		return nil
	}
	return &response.ItemSupplierQualityReportResponse{ID: q.ID, ItemSupplierID: q.ItemSupplierID, RegisteredOn: q.RegisteredOn, Status: q.Status, FileName: q.FileName, ContentType: q.ContentType, HasAttachment: len(q.Content) > 0 || q.ArquivoID != nil, Notes: q.Notes, CreatedAt: q.CreatedAt, CreatedBy: q.CreatedBy,
		Origin: q.Origem, PurchaseOrderCode: q.PurchaseOrderCode, Lot: q.Lot}
}

func toBlockEventResponses(x []*entity.BlockEvent) []response.ItemSupplierBlockEventResponse {
	out := make([]response.ItemSupplierBlockEventResponse, 0, len(x))
	for _, e := range x {
		out = append(out, response.ItemSupplierBlockEventResponse{ID: e.ID, ItemSupplierID: e.ItemSupplierID, Action: e.Action, Reason: e.Reason, ActorID: e.ActorID, CreatedAt: e.CreatedAt})
	}
	return out
}
