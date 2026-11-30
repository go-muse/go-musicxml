package musicxml

import (
	"context"

	"github.com/go-muse/musicxml/internal/validationlink"
	"github.com/go-muse/musicxml/validation"
)

// The adapter entry points of package validation, registered by it rather
// than exported. A mismatched signature panics at initialization.
var (
	validationAllocationSize                        = validationlink.Hook[func(int64) (int, error)]("AllocationSize")
	validationAccountChargeDocumentBytes            = validationlink.Hook[func(*validation.Account, int64) error]("Account.ChargeDocumentBytes")
	validationNewBarlineLocationPlan                = validationlink.Hook[func(validation.ContextPlanSpec) (validation.Plan, error)]("NewBarlineLocationPlan")
	validationNewBendReleaseSignPlan                = validationlink.Hook[func(validation.ConsumerSpec) (validation.Plan, error)]("NewBendReleaseSignPlan")
	validationNewChordDurationPlan                  = validationlink.Hook[func(validation.ConsumerSpec) (validation.Plan, error)]("NewChordDurationPlan")
	validationNewContainerMetadataContextPlan       = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewContainerMetadataContextPlan")
	validationNewDictionaryPlan                     = validationlink.Hook[func(*validation.CompiledSchema, validation.DictionaryOperation) (validation.Plan, error)]("NewDictionaryPlan")
	validationNewFigureNumberNumericPlan            = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewFigureNumberNumericPlan")
	validationNewGraphicalRepeatContentPlan         = validationlink.Hook[func(validation.ConsumerSpec) (validation.Plan, error)]("NewGraphicalRepeatContentPlan")
	validationNewLayoutContextPlan                  = validationlink.Hook[func(validation.ContextPlanSpec) (validation.Plan, error)]("NewLayoutContextPlan")
	validationNewLocalContextPlan                   = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewLocalContextPlan")
	validationNewLocalLinkContextPlan               = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewLocalLinkContextPlan")
	validationNewNavigationContextPlan              = validationlink.Hook[func(validation.ContextPlanSpec) (validation.Plan, error)]("NewNavigationContextPlan")
	validationNewNumeralKeyPlan                     = validationlink.Hook[func(validation.ConsumerSpec) (validation.Plan, error)]("NewNumeralKeyPlan")
	validationNewOpusLayoutContextPlan              = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewOpusLayoutContextPlan")
	validationNewPerformanceContextPlan             = validationlink.Hook[func(validation.ContextPlanSpec) (validation.Plan, error)]("NewPerformanceContextPlan")
	validationNewRepeatContextPlan                  = validationlink.Hook[func(validation.ContextPlanSpec) (validation.Plan, error)]("NewRepeatContextPlan")
	validationNewSchemaHintContextPlan              = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewSchemaHintContextPlan")
	validationNewSoundsMappingContextPlan           = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewSoundsMappingContextPlan")
	validationNewSourceContainerMetadataContextPlan = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewSourceContainerMetadataContextPlan")
	validationNewSourceLocalLinkContextPlan         = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewSourceLocalLinkContextPlan")
	validationNewSourceOriginPlan                   = validationlink.Hook[func(validation.Assembly) (validation.Plan, error)]("NewSourceOriginPlan")
	validationNewSourceSchemaHintContextPlan        = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewSourceSchemaHintContextPlan")
	validationNewSpanContextPlan                    = validationlink.Hook[func(validation.ContextPlanSpec) (validation.Plan, error)]("NewSpanContextPlan")
	validationNewTimeOnlyOrderPlan                  = validationlink.Hook[func(*validation.CompiledSchema) (validation.Plan, error)]("NewTimeOnlyOrderPlan")
	validationNewTimelinePlan                       = validationlink.Hook[func(validation.TimelinePlanSpec) (validation.Plan, error)]("NewTimelinePlan")
	validationNewXMLFragmentLinkContextPlan         = validationlink.Hook[func(*validation.CompiledSchema, bool) (validation.Plan, error)]("NewXMLFragmentLinkContextPlan")
	validationNewXSDPlanWithSourceDeclarations      = validationlink.Hook[func(*validation.CompiledSchema, validation.XSDCheck) (validation.Plan, error)]("NewXSDPlanWithSourceDeclarations")
	validationNewXSDRepresentabilityPlan            = validationlink.Hook[func(*validation.CompiledSchema, bool) (validation.Plan, error)]("NewXSDRepresentabilityPlan")
	validationCompiledSchemaShare                   = validationlink.Hook[func(*validation.CompiledSchema) *validation.CompiledSchema]("CompiledSchema.Share")
	validationResourceSnapshotRun                   = validationlink.Hook[func(validation.RunOptions) validation.RunOptions]("RunOptions.ResourceSnapshot")
	// validationSetFinishObserver is a test observation point only.
	validationSetFinishObserver = validationlink.Hook[func(func(string, *validation.Account)) func(string, *validation.Account)]("Session.SetFinishObserver")
	// validationSetWindowedStrategy is a test switch only.
	validationSetWindowedStrategy = validationlink.Hook[func(bool) bool]("Session.SetWindowedStrategy")
	// validationSetKeepTypedXSD is a test switch only.
	validationSetKeepTypedXSD = validationlink.Hook[func(bool) bool]("Session.SetKeepTypedXSD")
	// validationSetWindowObserver is a test observation point only.
	validationSetWindowObserver = validationlink.Hook[func(func(validation.NodeID, int, int)) func(validation.NodeID, int, int)]("Session.SetWindowObserver")
	// validationSetWindowBindObserver is a test observation point only.
	validationSetWindowBindObserver = validationlink.Hook[func(func(validation.NodeID)) func(validation.NodeID)]("Session.SetWindowBindObserver")
	// validationSetSegmentBindObserver is a test observation point only.
	validationSetSegmentBindObserver = validationlink.Hook[func(func(validation.NodeID, int, int)) func(validation.NodeID, int, int)]("Session.SetSegmentBindObserver")
	// validationSetTimelineObserver is a test observation point only. It is
	// called when a timeline service finalizes, with a canonical dump of its
	// records and their counts: facts, note origins, note playback contexts,
	// then the compact ones of each, then those left in the working maps, then
	// the most facts packed at once after the store's first pack.
	validationSetTimelineObserver = validationlink.Hook[func(func(func() string, [10]int)) func(func() string, [10]int)]("Session.SetTimelineObserver")
	// validationSetTimelineDegradationObserver is a test observation point
	// only. It receives, for each timeline windowed evaluation read, the
	// trigger that made Finish read it whole (0 when none did) and the number
	// of measures read as their windows closed.
	validationSetTimelineDegradationObserver = validationlink.Hook[func(func(int, int)) func(int, int)]("Session.SetTimelineDegradationObserver")
	// validationSetTimelineSpeculationTamper is a test switch only.
	validationSetTimelineSpeculationTamper = validationlink.Hook[func(string) string]("Session.SetTimelineSpeculationTamper")
	// validationSetSourceOriginWhole is a test switch only.
	validationSetSourceOriginWhole = validationlink.Hook[func(bool) bool]("Session.SetSourceOriginWhole")
	// validationSetWindowRulesOff is a test switch only.
	validationSetWindowRulesOff = validationlink.Hook[func(bool) bool]("Session.SetWindowRulesOff")
	// validationSetWindowRulesObserver is a test observation point only.
	validationSetWindowRulesObserver = validationlink.Hook[func(func(bool, int)) func(bool, int)]("Session.SetWindowRulesObserver")
	// validationSetWindowConsumersOff is a test switch only.
	validationSetWindowConsumersOff = validationlink.Hook[func(bool) bool]("Session.SetWindowConsumersOff")
	// validationSetWindowConsumersTamper is a test switch only.
	validationSetWindowConsumersTamper = validationlink.Hook[func(string) string]("Session.SetWindowConsumersTamper")
	// validationSetWindowConsumersObserver is a test observation point only:
	// it receives, when Finish settles the decisions windows made
	// provisionally, the assumption that failed (empty when it adopted them)
	// and how many there were.
	validationSetWindowConsumersObserver = validationlink.Hook[func(func(string, int)) func(string, int)]("Session.SetWindowConsumersObserver")
	// validationSetWindowPerformanceOff disables only windowed performance work.
	validationSetWindowPerformanceOff = validationlink.Hook[func(bool) bool]("Session.SetWindowPerformanceOff")
	// validationSetWindowPerformanceObserver reports provisional performance settlement.
	validationSetWindowPerformanceObserver = validationlink.Hook[func(func(string, int, int)) func(string, int, int)]("Session.SetWindowPerformanceObserver")
	// validationSetWindowSpansOff disables only windowed spans work.
	validationSetWindowSpansOff = validationlink.Hook[func(bool) bool]("Session.SetWindowSpansOff")
	// validationSetWindowSpansTamper breaks one assumption of windowed spans
	// work after each window: "covered", "retained" or "captured".
	validationSetWindowSpansTamper = validationlink.Hook[func(string) string]("Session.SetWindowSpansTamper")
	// validationSetWindowSpansObserver reports how windowed spans work ended:
	// with no reason when Finish adopted it, else the assumption that failed.
	validationSetWindowSpansObserver = validationlink.Hook[func(func(string, int)) func(string, int)]("Session.SetWindowSpansObserver")
	// validationSetWindowRepeatsOff disables only the windows' repeat search.
	validationSetWindowRepeatsOff = validationlink.Hook[func(bool) bool]("Session.SetWindowRepeatsOff")
	// validationSetWindowRepeatsTamper breaks one assumption of the windows'
	// repeat search.
	validationSetWindowRepeatsTamper = validationlink.Hook[func(string) string]("Session.SetWindowRepeatsTamper")
	// validationSetWindowRepeatsObserver reports how the windows' repeat
	// search ended: no reason when Finish adopted it, otherwise the
	// assumption that failed, with the number of windows searched.
	validationSetWindowRepeatsObserver = validationlink.Hook[func(func(string, int)) func(string, int)]("Session.SetWindowRepeatsObserver")
	// validationSetWindowNavigationOff disables only what windows keep for
	// the navigation provider.
	validationSetWindowNavigationOff = validationlink.Hook[func(bool) bool]("Session.SetWindowNavigationOff")
	// validationSetWindowNavigationTamper breaks one assumption of what
	// windows keep for the navigation provider.
	validationSetWindowNavigationTamper = validationlink.Hook[func(string) string]("Session.SetWindowNavigationTamper")
	// validationSetWindowNavigationObserver reports how that work ended: no
	// reason when Finish adopted it, otherwise the assumption that failed,
	// with the number of windows read.
	validationSetWindowNavigationObserver = validationlink.Hook[func(func(string, int)) func(string, int)]("Session.SetWindowNavigationObserver")
	// validationObserveFindingKeyOrder is a test observation point only.
	validationObserveFindingKeyOrder                 = validationlink.Hook[func(func(bool, int))]("Report.SetFindingKeyObserver")
	validationShareDictionarySet                     = validationlink.Hook[func(context.Context, *validation.DictionarySet, *validation.Account) (*validation.DictionarySet, error)]("ShareDictionarySet")
	validationEngineSourceAttributeLexicalProvider   = validationlink.Hook[func(*validation.Engine, validation.ProfileID, validation.Assembly) (validation.RuleKey, bool)]("Engine.SourceAttributeLexicalProvider")
	validationEngineSourceDTDIDsSelected             = validationlink.Hook[func(*validation.Engine, validation.ProfileID) bool]("Engine.SourceDTDIDsSelected")
	validationEngineSourceOriginProvider             = validationlink.Hook[func(*validation.Engine, validation.ProfileID, validation.Assembly) (validation.RuleKey, bool)]("Engine.SourceOriginProvider")
	validationSessionCompleteSourceDTDIDs            = validationlink.Hook[func(*validation.Session, context.Context, string) error]("Session.CompleteSourceDTDIDs")
	validationSessionCompleteSourceOrigins           = validationlink.Hook[func(*validation.Session, context.Context, validation.RuleKey, validation.Evidence[bool]) error]("Session.CompleteSourceOrigins")
	validationSessionSourceAttributeLexical          = validationlink.Hook[func(*validation.Session, context.Context, validation.RuleKey, validation.NodeRef, validation.QName, validation.Evidence[string]) error]("Session.SourceAttributeLexical")
	validationSessionSourceDTDIDAttribute            = validationlink.Hook[func(*validation.Session, context.Context, validation.SourceDTDIDAttribute) error]("Session.SourceDTDIDAttribute")
	validationSessionSourceDTDIDDomain               = validationlink.Hook[func(*validation.Session, context.Context, validation.SourceDTDIDDomain) error]("Session.SourceDTDIDDomain")
	validationSessionSourceDTDIDsSelected            = validationlink.Hook[func(*validation.Session) bool]("Session.SourceDTDIDsSelected")
	validationSessionSourceEntityDeclarations        = validationlink.Hook[func(*validation.Session, context.Context, validation.SourceEntityDeclarations) error]("Session.SourceEntityDeclarations")
	validationSessionSourceOrigin                    = validationlink.Hook[func(*validation.Session, context.Context, validation.RuleKey, validation.SourceOriginContextResult) error]("Session.SourceOrigin")
	validationCompiledPackageCatalogBegin            = validationlink.Hook[func(*validation.CompiledPackageCatalog, context.Context, validation.RunOptions) (*validation.PackageSession, error)]("CompiledPackageCatalog.Begin")
	validationPackageSessionAddResource              = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.ResourcePin, *validation.ResourceSnapshot, bool) (validation.ResourceAssessmentID, error)]("PackageSession.AddResource")
	validationPackageSessionAdoptResource            = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.ResourceAssessmentID, validation.ResourceAdoptionOptions) (validation.ResourceAdoptionID, error)]("PackageSession.AdoptResource")
	validationPackageSessionAdoption                 = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.ResourceAdoptionID) (*validation.ResourceAdoption, error)]("PackageSession.Adoption")
	validationPackageSessionExpansionOwner           = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.ResourceAdoptionID) (validation.ResourceAdoptionID, error)]("PackageSession.ExpansionOwner")
	validationPackageSessionFinish                   = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.PackageCompletion) (validation.AssessmentBundle, error)]("PackageSession.Finish")
	validationPackageSessionFinishWithRetainedBundle = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.PackageCompletion) (validation.AssessmentBundle, *validation.ReportLease, error)]("PackageSession.FinishWithRetainedBundle")
	validationPackageSessionObserveAssociation       = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.AssociationRequest, validation.AssociationResult) error]("PackageSession.ObserveAssociation")
	validationPackageSessionObserveEdge              = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.PackageEdgeObservation) error]("PackageSession.ObserveEdge")
	validationPackageSessionObserveEntry             = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.PackageEntryObservation) error]("PackageSession.ObserveEntry")
	validationPackageSessionObserveFileMetadata      = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.PackageFileMetadataObservation) error]("PackageSession.ObserveFileMetadata")
	validationPackageSessionObserveImageMetadata     = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.ResourceAdoptionID, uint64, validation.ImageMetadataRequest, validation.ResourceResult) error]("PackageSession.ObserveImageMetadata")
	validationPackageSessionObserveMimetype          = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.PackageMimetypeObservation) error]("PackageSession.ObserveMimetype")
	validationPackageSessionObserveRoles             = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.ResourceRoleResult) error]("PackageSession.ObserveRoles")
	validationPackageSessionObserveRootfile          = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.PackageRootfileObservation) error]("PackageSession.ObserveRootfile")
	validationPackageSessionOpenPackage              = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.PackageIdentity) error]("PackageSession.OpenPackage")
	validationPackageSessionRecordResourceFailure    = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.ResourcePin, validation.Report, error) error]("PackageSession.RecordResourceFailure")
	validationPackageSessionSealEnumeration          = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.PackageEnumeration) error]("PackageSession.SealEnumeration")
	validationPackageSessionSealResourceExpansion    = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.ResourceAdoptionID, validation.Evidence[bool]) error]("PackageSession.SealResourceExpansion")
	validationPackageSessionSealResourceMembers      = validationlink.Hook[func(*validation.PackageSession, context.Context, validation.PackageID, validation.Evidence[bool]) error]("PackageSession.SealResourceMembers")
	validationPackageSessionTerminalCause            = validationlink.Hook[func(*validation.PackageSession) error]("PackageSession.TerminalCause")
)
